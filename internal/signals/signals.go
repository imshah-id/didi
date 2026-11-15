// Package signals names factual, dated conditions of an instrument's series
// and events (PRD-F8, ADR-0001). A signal is a statement — "the last close is
// 12% below the 200-observation average" — never a judgement. Names describe
// the condition; CheckName rejects the vocabulary of advice. There is no
// aggregation of any kind.
package signals

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/phbpx/didi/internal/analytics"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
)

// Params select the instrument.
type Params struct {
	CodNeg string
	TpMerc string
	CodBDI string
	// Today anchors "days since" and "upcoming"; default civil.Today().
	Today civil.Date
}

// Signal is one dated fact.
type Signal struct {
	Name   string         `json:"name"`
	Value  float64        `json:"value"`
	Unit   string         `json:"unit"` // ratio | ratio_annualized | brl | days | observations | count
	AsOf   civil.Date     `json:"as_of"`
	Window string         `json:"window,omitempty"`
	Source string         `json:"source"` // adjusted | raw | events | calendar
	Detail map[string]any `json:"detail,omitempty"`
}

// Unavailable names a signal that could not be computed and why.
type Unavailable struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Result is the answer.
type Result struct {
	Revision    int64            `json:"revision"`
	Instrument  query.Instrument `json:"instrument"`
	AsOf        civil.Date       `json:"as_of"` // last observation
	Today       civil.Date       `json:"today"`
	Signals     []Signal         `json:"signals"`
	Unavailable []Unavailable    `json:"unavailable"`
	Notes       []string         `json:"notes"`
}

// Notes travel with every result.
var Notes = []string{
	"Each signal is a dated factual statement about the series or the events, computed on demand; none is a recommendation and they are not meant to be combined into one (ADR-0001).",
	"Returns, moving averages, volatility and drawdown use the event-adjusted series (mode all); prices, 52-week extremes and yields use raw, as-traded prices. 'source' says which.",
	"Yield = gross distributions with com date in the last 365 days ÷ last raw close per unit; before tax, no reinvestment.",
}

// Forbidden lists vocabulary that turns a fact into advice. CheckName and the
// package tests enforce it on every signal name.
var Forbidden = []string{"buy", "sell", "hold", "bullish", "bearish", "oversold", "overbought", "strong", "weak", "score", "rating", "strength", "recommend", "target",
	// ADR-0001 Emenda 1, rule 2-A item 5: no vocabulary of ordering by merit.
	"top", "best", "worst", "rank", "pick", "winner"}

// Scalar lists the signals whose value is one number that stands on its own,
// so it can be compared with a threshold (screen, ADR-0001 rule 2-A).
// last_distribution and upcoming_payments are structures (their meaning is in
// 'detail') and stay out.
var Scalar = []string{
	"last_close", "days_since_last_observation", "median_volume_21d",
	"distance_from_52w_high", "distance_from_52w_low", "at_52w_high", "at_52w_low",
	"return_21d", "return_63d", "return_126d", "return_252d", "return_ytd",
	"distance_from_sma_21", "distance_from_sma_50", "distance_from_sma_200",
	"realized_volatility_21d", "realized_volatility_63d", "drawdown_from_peak",
	"trailing_distributions_12m", "distributions_count_12m", "trailing_yield_12m",
}

// IsScalar reports whether name is a signal that accepts a threshold.
func IsScalar(name string) bool {
	return slices.Contains(Scalar, name)
}

// CheckName rejects names that describe an action or a judgement.
func CheckName(name string) error {
	n := strings.ToLower(name)
	for _, f := range Forbidden {
		if strings.Contains(n, f) {
			return fmt.Errorf("signals: name %q contains forbidden term %q (ADR-0001)", name, f)
		}
	}
	return nil
}

// Service binds the price core.
type Service struct {
	qs *query.Service
	ev *events.Service
	an *analytics.Service
}

// New builds the service.
func New(qs *query.Service, ev *events.Service) *Service {
	return &Service{qs: qs, ev: ev, an: analytics.New(qs, ev)}
}

const (
	lookback52w  = 252
	yieldDays    = 365
	volumeWindow = 21
)

var returnWindows = []int{21, 63, 126, 252}
var smaWindows = []int{21, 50, 200}
var volWindows = []int{21, 63}

// Compute returns the signals of one instrument.
func (s *Service) Compute(ctx context.Context, p Params) (*Result, error) {
	if p.CodNeg == "" {
		return nil, errors.New("signals: codneg is required")
	}
	if p.Today.IsZero() {
		p.Today = civil.Today()
	}
	res := &Result{Today: p.Today, Signals: []Signal{}, Unavailable: []Unavailable{}, Notes: Notes}
	miss := func(name, reason string) { res.Unavailable = append(res.Unavailable, Unavailable{name, reason}) }
	add := func(sig Signal) {
		if err := CheckName(sig.Name); err != nil {
			panic(err) // a programming error, caught by tests
		}
		res.Signals = append(res.Signals, sig)
	}

	// Raw series (whole history; needed for 52w extremes and as_of).
	raw, err := s.an.Compute(ctx, analytics.Params{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI, Source: analytics.SourceRaw, Rolling: true})
	if err != nil {
		return nil, err
	}
	res.Instrument, res.Revision = raw.Instrument, raw.Revision
	rrows := raw.Rolling
	last := rrows[len(rrows)-1]
	res.AsOf = last.Date
	fatcot := 1.0
	// Price per unit: the raw close is per lot of fatcot units.
	if lq, err := s.qs.Latest(ctx, []string{p.CodNeg}, query.InstrumentFilter{TpMerc: p.TpMerc, CodBDI: p.CodBDI}); err == nil {
		for _, q := range lq.Quotes {
			if q.Instrument.ID == res.Instrument.ID && q.Latest.FatCot > 0 {
				fatcot = float64(q.Latest.FatCot)
			}
		}
	}
	lastUnit := last.Close / fatcot

	add(Signal{Name: "last_close", Value: last.Close, Unit: "brl", AsOf: last.Date, Source: "raw",
		Detail: map[string]any{"fatcot": fatcot, "per_unit": lastUnit}})
	add(Signal{Name: "days_since_last_observation", Value: float64(civil.WeekdaysSince(last.Date, p.Today)), Unit: "days", AsOf: p.Today, Source: "calendar",
		Detail: map[string]any{"last_observation": last.Date.String(), "weekdays_only": true}})

	// Median daily financial volume: how much money changed hands on a
	// typical recent day. The median ignores the one-off block trade.
	vols, err := s.qs.RecentVolumes(ctx, res.Instrument.ID, volumeWindow)
	if err != nil {
		return nil, err
	}
	if len(vols) < volumeWindow {
		miss("median_volume_21d", fmt.Sprintf("needs %d observations, have %d", volumeWindow, len(vols)))
	} else {
		slices.Sort(vols)
		add(Signal{Name: "median_volume_21d", Value: float64(vols[volumeWindow/2]) / 100, Unit: "brl", AsOf: last.Date, Window: fmt.Sprintf("%d observations", volumeWindow), Source: "raw",
			Detail: map[string]any{"financial_volume": true}})
	}

	// 52-week extremes on raw prices.
	if len(rrows) >= 2 {
		win := rrows
		if len(win) > lookback52w {
			win = win[len(win)-lookback52w:]
		}
		hi, lo := win[0], win[0]
		for _, r := range win[1:] {
			if r.Close > hi.Close {
				hi = r
			}
			if r.Close < lo.Close {
				lo = r
			}
		}
		w := fmt.Sprintf("%d observations", len(win))
		add(Signal{Name: "distance_from_52w_high", Value: last.Close/hi.Close - 1, Unit: "ratio", AsOf: last.Date, Window: w, Source: "raw",
			Detail: map[string]any{"high": hi.Close, "high_date": hi.Date.String()}})
		add(Signal{Name: "distance_from_52w_low", Value: last.Close/lo.Close - 1, Unit: "ratio", AsOf: last.Date, Window: w, Source: "raw",
			Detail: map[string]any{"low": lo.Close, "low_date": lo.Date.String()}})
		add(Signal{Name: "at_52w_high", Value: boolf(last.Date == hi.Date), Unit: "boolean", AsOf: last.Date, Window: w, Source: "raw"})
		add(Signal{Name: "at_52w_low", Value: boolf(last.Date == lo.Date), Unit: "boolean", AsOf: last.Date, Window: w, Source: "raw"})
		if len(rrows) < lookback52w {
			miss("52w_window_complete", fmt.Sprintf("only %d observations in the base; 52-week signals use all of them", len(rrows)))
		}
	}

	// Adjusted series for returns, averages, volatility, drawdown.
	adj, err := s.an.Compute(ctx, analytics.Params{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI, Rolling: true,
		Params: indicators.Params{Windows: smaWindows, VolWindow: 21}})
	if err != nil {
		return nil, err
	}
	arows := adj.Rolling
	alast := arows[len(arows)-1]
	if adj.Clipped {
		miss("adjusted_history_complete", adj.ClipReason)
	}
	for _, n := range returnWindows {
		name := fmt.Sprintf("return_%dd", n)
		if len(arows) <= n {
			miss(name, fmt.Sprintf("needs %d earlier observations, have %d", n, len(arows)-1))
			continue
		}
		base := arows[len(arows)-1-n]
		add(Signal{Name: name, Value: alast.Close/base.Close - 1, Unit: "ratio", AsOf: alast.Date, Window: fmt.Sprintf("%d observations", n), Source: "adjusted",
			Detail: map[string]any{"from": base.Date.String(), "events_used": adj.EventsUsed}})
	}
	// Year to date: against the last close of the previous year.
	var prevYearLast *indicators.Row
	for i := range arows {
		if arows[i].Date.Year < alast.Date.Year {
			prevYearLast = &arows[i]
		}
	}
	if prevYearLast != nil {
		add(Signal{Name: "return_ytd", Value: alast.Close/prevYearLast.Close - 1, Unit: "ratio", AsOf: alast.Date, Window: fmt.Sprintf("since %s", prevYearLast.Date), Source: "adjusted"})
	} else {
		miss("return_ytd", "no observation from the previous year in the base")
	}
	for _, n := range smaWindows {
		name := fmt.Sprintf("distance_from_sma_%d", n)
		sma, _ := alast.Average(n)
		if sma == nil || *sma == 0 {
			miss(name, fmt.Sprintf("needs %d observations, have %d", n, len(arows)))
			continue
		}
		add(Signal{Name: name, Value: alast.Close/(*sma) - 1, Unit: "ratio", AsOf: alast.Date, Window: fmt.Sprintf("%d observations", n), Source: "adjusted",
			Detail: map[string]any{"sma": *sma, "close": alast.Close}})
	}
	var logs []float64
	for _, r := range arows {
		if r.LogReturn != nil {
			logs = append(logs, *r.LogReturn)
		}
	}
	for _, n := range volWindows {
		name := fmt.Sprintf("realized_volatility_%dd", n)
		if len(logs) < n {
			miss(name, fmt.Sprintf("needs %d daily returns, have %d", n, len(logs)))
			continue
		}
		add(Signal{Name: name, Value: stddev(logs[len(logs)-n:]) * math.Sqrt(252), Unit: "ratio_annualized", AsOf: alast.Date, Window: fmt.Sprintf("%d observations", n), Source: "adjusted"})
	}
	// Drawdown from the all-time adjusted peak.
	peakIdx := 0
	for i, r := range arows {
		if r.Close > arows[peakIdx].Close {
			peakIdx = i
		}
	}
	add(Signal{Name: "drawdown_from_peak", Value: alast.Drawdown, Unit: "ratio", AsOf: alast.Date, Window: fmt.Sprintf("since %s", arows[0].Date), Source: "adjusted",
		Detail: map[string]any{"peak": arows[peakIdx].Close, "peak_date": arows[peakIdx].Date.String(), "observations_since_peak": len(arows) - 1 - peakIdx}})

	// Events: trailing distributions, last one, upcoming payments.
	if err := s.eventSignals(ctx, res, lastUnit, p.Today, add, miss); err != nil {
		return nil, err
	}
	return res, nil
}

// eventScalars are the scalar signals that need confirmed cash events.
var eventScalars = []string{"trailing_distributions_12m", "distributions_count_12m", "trailing_yield_12m"}

func (s *Service) eventSignals(ctx context.Context, res *Result, lastUnit float64, today civil.Date, add func(Signal), miss func(string, string)) error {
	isin := res.Instrument.CodIsi
	if isin == "" {
		for _, n := range eventScalars {
			miss(n, "instrument has no ISIN")
		}
		return nil
	}
	lr, err := s.ev.List(ctx, events.ListParams{ISIN: isin, Statuses: []string{events.StatusConfirmed}, Limit: 5000})
	if err != nil {
		return err
	}
	var cash []events.Event
	for _, e := range lr.Events {
		if events.IsCash(e.Type) && e.Value != nil {
			cash = append(cash, e)
		}
	}
	if len(cash) == 0 {
		for _, n := range eventScalars {
			miss(n, "no confirmed cash distributions for ISIN "+isin)
		}
		miss("last_distribution", "no confirmed cash distributions")
		return nil
	}
	since := res.AsOf.AddDays(-yieldDays)
	var sum float64
	count := 0
	last := cash[0]
	var upcoming []map[string]any
	for _, e := range cash {
		v := float64(*e.Value) / 1e11
		if e.ComDate.After(since) && !e.ComDate.After(res.AsOf) {
			sum += v
			count++
		}
		if e.ComDate.After(last.ComDate) {
			last = e
		}
		if !e.PaymentDate.IsZero() && e.PaymentDate.After(today) {
			upcoming = append(upcoming, map[string]any{"event_id": e.ID, "type": e.Type, "com_date": e.ComDate.String(), "payment_date": e.PaymentDate.String(), "value": e.ValueText})
		}
	}
	w := fmt.Sprintf("com dates in (%s, %s]", since, res.AsOf)
	add(Signal{Name: "trailing_distributions_12m", Value: sum, Unit: "brl", AsOf: res.AsOf, Window: w, Source: "events", Detail: map[string]any{"count": count, "isin": isin}})
	add(Signal{Name: "distributions_count_12m", Value: float64(count), Unit: "count", AsOf: res.AsOf, Window: w, Source: "events", Detail: map[string]any{"isin": isin}})
	if lastUnit > 0 {
		add(Signal{Name: "trailing_yield_12m", Value: sum / lastUnit, Unit: "ratio", AsOf: res.AsOf, Window: w, Source: "events",
			Detail: map[string]any{"distributions": sum, "price_per_unit": lastUnit}})
	} else {
		miss("trailing_yield_12m", "last close is not positive")
	}
	add(Signal{Name: "last_distribution", Value: float64(*last.Value) / 1e11, Unit: "brl", AsOf: last.ComDate, Source: "events",
		Detail: map[string]any{"event_id": last.ID, "type": last.Type, "com_date": last.ComDate.String(), "ex_date": last.ExDate.String(), "payment_date": last.PaymentDate.String()}})
	add(Signal{Name: "upcoming_payments", Value: float64(len(upcoming)), Unit: "count", AsOf: today, Source: "events", Detail: map[string]any{"payments": upcoming}})
	return nil
}

func boolf(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func stddev(xs []float64) float64 {
	if len(xs) < 2 {
		return 0
	}
	var m float64
	for _, x := range xs {
		m += x
	}
	m /= float64(len(xs))
	var ss float64
	for _, x := range xs {
		ss += (x - m) * (x - m)
	}
	return math.Sqrt(ss / float64(len(xs)-1))
}
