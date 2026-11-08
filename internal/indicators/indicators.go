// Package indicators computes derived statistics over a daily price series.
// It is pure: no database, no network, no knowledge of where prices come
// from. Callers decide whether to feed it the adjusted or the raw series and
// must say which in their output.
//
// Numbers are float64: these are statistics, not source monetary values,
// and they are never persisted (PRD-F7 §2).
package indicators

import (
	"math"
	"sort"

	"github.com/phbpx/didi/internal/types/civil"
)

// Point is one observation of the series.
type Point struct {
	Date  civil.Date
	Close float64
}

// Params tune the computation.
type Params struct {
	// Windows for moving averages (default 21, 50, 200).
	Windows []int
	// VolWindow is the rolling volatility window in observations (default 21).
	VolWindow int
	// TradingDays per year for annualization (default 252).
	TradingDays int
}

func (p Params) norm() Params {
	if len(p.Windows) == 0 {
		p.Windows = []int{21, 50, 200}
	}
	if p.VolWindow <= 1 {
		p.VolWindow = 21
	}
	if p.TradingDays <= 0 {
		p.TradingDays = 252
	}
	return p
}

// Summary describes a whole series.
type Summary struct {
	From         civil.Date `json:"from"`
	To           civil.Date `json:"to"`
	Observations int        `json:"observations"`
	FirstClose   float64    `json:"first_close"`
	LastClose    float64    `json:"last_close"`
	// TotalReturn is last/first − 1.
	TotalReturn float64 `json:"total_return"`
	// CAGR is the compound annual growth rate over calendar years (days/365.25).
	CAGR float64 `json:"cagr"`
	// Volatility is the sample standard deviation of daily log returns,
	// annualized by sqrt(TradingDays).
	Volatility float64 `json:"volatility"`
	// MaxDrawdown is the largest peak-to-trough fall, as a negative fraction.
	MaxDrawdown     float64    `json:"max_drawdown"`
	MaxDrawdownPeak civil.Date `json:"max_drawdown_peak"`
	MaxDrawdownLow  civil.Date `json:"max_drawdown_trough"`
	High            float64    `json:"high"`
	HighDate        civil.Date `json:"high_date"`
	Low             float64    `json:"low"`
	LowDate         civil.Date `json:"low_date"`
	// BestDay / WorstDay are the extreme daily simple returns.
	BestDay      float64    `json:"best_day"`
	BestDayDate  civil.Date `json:"best_day_date"`
	WorstDay     float64    `json:"worst_day"`
	WorstDayDate civil.Date `json:"worst_day_date"`
}

// Row is one observation with rolling indicators. Pointers are nil while a
// window has not accumulated enough observations.
type Row struct {
	Date       civil.Date      `json:"date"`
	Close      float64         `json:"close"`
	Return     *float64        `json:"return,omitempty"`     // daily simple return
	LogReturn  *float64        `json:"log_return,omitempty"` // ln(close/prev)
	Averages   []MovingAverage `json:"averages,omitempty"`   // one per requested window, in order
	Volatility *float64        `json:"volatility,omitempty"` // rolling, annualized
	Drawdown   float64         `json:"drawdown"`             // from running peak, ≤ 0
	Cumulative float64         `json:"cumulative_return"`    // close/first − 1
}

// MovingAverage holds the SMA and EMA of one window; nil until the window
// has enough observations.
type MovingAverage struct {
	Window int      `json:"window"`
	SMA    *float64 `json:"sma,omitempty"`
	EMA    *float64 `json:"ema,omitempty"`
}

// Average returns the moving averages of window n, if computed.
func (r Row) Average(n int) (sma, ema *float64) {
	for _, a := range r.Averages {
		if a.Window == n {
			return a.SMA, a.EMA
		}
	}
	return nil, nil
}

// Summarize computes the Summary of an ascending series. Fewer than two
// points yield a Summary with zero rates.
func Summarize(series []Point, p Params) Summary {
	p = p.norm()
	s := sorted(series)
	var sum Summary
	if len(s) == 0 {
		return sum
	}
	sum.From, sum.To, sum.Observations = s[0].Date, s[len(s)-1].Date, len(s)
	sum.FirstClose, sum.LastClose = s[0].Close, s[len(s)-1].Close
	sum.High, sum.HighDate, sum.Low, sum.LowDate = s[0].Close, s[0].Date, s[0].Close, s[0].Date
	if len(s) < 2 {
		return sum
	}
	if sum.FirstClose > 0 {
		sum.TotalReturn = sum.LastClose/sum.FirstClose - 1
		days := sum.To.Time().Sub(sum.From.Time()).Hours() / 24
		if years := days / 365.25; years > 0 && sum.LastClose > 0 {
			sum.CAGR = math.Pow(sum.LastClose/sum.FirstClose, 1/years) - 1
		}
	}
	var logs []float64
	peak, peakDate := s[0].Close, s[0].Date
	sum.BestDay, sum.WorstDay = math.Inf(-1), math.Inf(1)
	for i := 1; i < len(s); i++ {
		cur, prev := s[i], s[i-1]
		if cur.Close > sum.High {
			sum.High, sum.HighDate = cur.Close, cur.Date
		}
		if cur.Close < sum.Low {
			sum.Low, sum.LowDate = cur.Close, cur.Date
		}
		if prev.Close > 0 && cur.Close > 0 {
			r := cur.Close/prev.Close - 1
			logs = append(logs, math.Log(cur.Close/prev.Close))
			if r > sum.BestDay {
				sum.BestDay, sum.BestDayDate = r, cur.Date
			}
			if r < sum.WorstDay {
				sum.WorstDay, sum.WorstDayDate = r, cur.Date
			}
		}
		if cur.Close > peak {
			peak, peakDate = cur.Close, cur.Date
		} else if peak > 0 {
			if dd := cur.Close/peak - 1; dd < sum.MaxDrawdown {
				sum.MaxDrawdown, sum.MaxDrawdownPeak, sum.MaxDrawdownLow = dd, peakDate, cur.Date
			}
		}
	}
	if math.IsInf(sum.BestDay, 0) {
		sum.BestDay, sum.WorstDay = 0, 0
	}
	sum.Volatility = stddev(logs) * math.Sqrt(float64(p.TradingDays))
	return sum
}

// Roll computes rolling indicators for every observation of an ascending
// series.
func Roll(series []Point, p Params) []Row {
	p = p.norm()
	s := sorted(series)
	rows := make([]Row, len(s))
	if len(s) == 0 {
		return rows
	}
	first := s[0].Close
	peak := s[0].Close
	var logs []float64
	ema := map[int]float64{}
	emaReady := map[int]bool{}
	for i, pt := range s {
		row := Row{Date: pt.Date, Close: pt.Close}
		if first > 0 {
			row.Cumulative = pt.Close/first - 1
		}
		if i > 0 && s[i-1].Close > 0 && pt.Close > 0 {
			r := pt.Close/s[i-1].Close - 1
			lr := math.Log(pt.Close / s[i-1].Close)
			row.Return, row.LogReturn = &r, &lr
			logs = append(logs, lr)
		}
		if pt.Close > peak {
			peak = pt.Close
		}
		if peak > 0 {
			row.Drawdown = pt.Close/peak - 1
		}
		for _, n := range p.Windows {
			ma := MovingAverage{Window: n}
			if i+1 >= n {
				avg := mean(closes(s[i+1-n : i+1]))
				ma.SMA = &avg
				if !emaReady[n] {
					ema[n], emaReady[n] = avg, true // seed EMA with the first SMA
				} else {
					alpha := 2 / float64(n+1)
					ema[n] = alpha*pt.Close + (1-alpha)*ema[n]
				}
				v := ema[n]
				ma.EMA = &v
			}
			row.Averages = append(row.Averages, ma)
		}
		if len(logs) >= p.VolWindow {
			v := stddev(logs[len(logs)-p.VolWindow:]) * math.Sqrt(float64(p.TradingDays))
			row.Volatility = &v
		}
		rows[i] = row
	}
	return rows
}

func sorted(series []Point) []Point {
	s := append([]Point(nil), series...)
	sort.SliceStable(s, func(i, j int) bool { return s[i].Date.Before(s[j].Date) })
	return s
}

func closes(pts []Point) []float64 {
	out := make([]float64, len(pts))
	for i, p := range pts {
		out[i] = p.Close
	}
	return out
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var t float64
	for _, x := range xs {
		t += x
	}
	return t / float64(len(xs))
}

// stddev is the sample standard deviation (n−1).
func stddev(xs []float64) float64 {
	if len(xs) < 2 {
		return 0
	}
	m := mean(xs)
	var ss float64
	for _, x := range xs {
		ss += (x - m) * (x - m)
	}
	return math.Sqrt(ss / float64(len(xs)-1))
}
