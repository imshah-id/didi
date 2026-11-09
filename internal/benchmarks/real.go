package benchmarks

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/phbpx/didi/internal/analytics"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
)

// RealParams select the asset and window for a real (inflation-deflated) return.
type RealParams struct {
	CodNeg string
	TpMerc string
	CodBDI string
	From   civil.Date
	To     civil.Date
	Source string // adjusted (default) | raw
	Series string // deflator series; default IPCA
}

// Inflation describes the deflator window actually used.
type Inflation struct {
	Series        string     `json:"series"`
	FromMonth     civil.Date `json:"from_month"` // first month accumulated (first day)
	ToMonth       civil.Date `json:"to_month"`   // last month accumulated (first day)
	Months        int        `json:"months"`
	Accumulated   float64    `json:"accumulated"`    // Π(1+ipca_m) − 1
	LastPublished civil.Date `json:"last_published"` // last month in the base (first day)
}

// RealReturn is the answer (PRD-F9 §6).
type RealReturn struct {
	Revision   int64            `json:"revision"`
	Instrument query.Instrument `json:"instrument"`
	Source     string           `json:"source"`
	From       civil.Date       `json:"from"` // effective nominal window
	To         civil.Date       `json:"to"`
	Nominal    struct {
		TotalReturn float64 `json:"total_return"`
		CAGR        float64 `json:"cagr"`
	} `json:"nominal"`
	Inflation       Inflation `json:"inflation"`
	RealTotalReturn float64   `json:"real_total_return"` // (1+nominal)/(1+inflation) − 1
	RealCAGR        float64   `json:"real_cagr"`
	Clipped         bool      `json:"clipped"`
	ClipReason      string    `json:"clip_reason,omitempty"`
	Notes           []string  `json:"notes"`
}

// RealNotes travel with every result.
var RealNotes = []string{
	"Real return = (1 + nominal) / (1 + accumulated inflation) − 1, with the nominal leg from the event-adjusted series (mode all) unless source=raw.",
	"Inflation is accumulated over WHOLE months: from the month after 'from' through the month of 'to'. A window inside a single month has zero inflation. Nothing is interpolated inside a month.",
	"The IPCA of a month is published in the following month; when 'to' falls in a month not yet published, the window is clipped to the last day of the last published month and 'clipped' is true.",
	"Gross figures: no tax, no reinvestment. Not a recommendation (ADR-0001).",
}

// ErrNoInflation is returned when the deflator series is missing.
var ErrNoInflation = errors.New("benchmarks: no inflation series in the base; run `didi rates update --series IPCA`")

// RealReturn deflates the nominal return of an instrument by a monthly
// inflation series.
func (s *Service) RealReturn(ctx context.Context, p RealParams) (*RealReturn, error) {
	if p.CodNeg == "" {
		return nil, errors.New("benchmarks: codneg is required")
	}
	if p.Series == "" {
		p.Series = SeriesIPCA
	}
	if p.Source == "" {
		p.Source = analytics.SourceAdjusted
	}
	months, err := s.monthlySeries(ctx, p.Series)
	if err != nil {
		return nil, err
	}
	if len(months) == 0 {
		return nil, ErrNoInflation
	}
	lastPublished := months[len(months)-1].month

	// Nominal leg, first pass to learn the effective dates.
	nom, err := s.an.Compute(ctx, analytics.Params{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI, From: p.From, To: p.To, Source: p.Source})
	if err != nil {
		return nil, err
	}
	res := &RealReturn{Revision: nom.Revision, Instrument: nom.Instrument, Source: nom.Source, Notes: RealNotes}
	from, to := nom.Covered.From, nom.Covered.To

	// Clip 'to' to the last day of the last published month.
	if monthOf(to).After(lastPublished) {
		clipTo := lastDayOfMonth(lastPublished)
		if !clipTo.After(from) {
			return nil, fmt.Errorf("benchmarks: %s is published only through %s, before the window starts (%s)", p.Series, lastPublished.Time().Format("2006-01"), from)
		}
		nom, err = s.an.Compute(ctx, analytics.Params{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI, From: p.From, To: clipTo, Source: p.Source})
		if err != nil {
			return nil, err
		}
		res.Clipped = true
		res.ClipReason = fmt.Sprintf("%s published through %s; nominal window clipped from %s to %s", p.Series, lastPublished.Time().Format("2006-01"), to, nom.Covered.To)
		from, to = nom.Covered.From, nom.Covered.To
	}
	res.From, res.To = from, to
	res.Nominal.TotalReturn, res.Nominal.CAGR = nom.Summary.TotalReturn, nom.Summary.CAGR

	infl, err := accumulate(months, p.Series, from, to)
	if err != nil {
		return nil, err
	}
	res.Inflation = infl
	res.RealTotalReturn, res.RealCAGR = Deflate(res.Nominal.TotalReturn, infl.Accumulated, from, to)
	return res, nil
}

// accumulate compounds whole months after month(from) through month(to).
func accumulate(months []monthPoint, series string, from, to civil.Date) (Inflation, error) {
	startMonth := addMonths(monthOf(from), 1)
	endMonth := monthOf(to)
	infl := Inflation{Series: series, Accumulated: 0}
	if len(months) > 0 {
		infl.LastPublished = months[len(months)-1].month
	}
	factor := 1.0
	for _, m := range months {
		if m.month.Before(startMonth) || m.month.After(endMonth) {
			continue
		}
		if infl.Months == 0 {
			infl.FromMonth = m.month
		}
		infl.ToMonth = m.month
		infl.Months++
		factor *= 1 + m.rate/100
	}
	if infl.Months > 0 && expectedMonths(startMonth, endMonth) != infl.Months {
		return infl, fmt.Errorf("benchmarks: %s has gaps between %s and %s (%d of %d months)", series,
			startMonth.Time().Format("2006-01"), endMonth.Time().Format("2006-01"), infl.Months, expectedMonths(startMonth, endMonth))
	}
	infl.Accumulated = factor - 1
	return infl, nil
}

// Deflate turns a nominal total return over [from, to] into a real one and
// its annualized rate: real = (1 + nominal) / (1 + inflation) − 1.
func Deflate(nominal, inflation float64, from, to civil.Date) (realTotal, realCAGR float64) {
	realTotal = (1+nominal)/(1+inflation) - 1
	if years := to.Time().Sub(from.Time()).Hours() / 24 / 365.25; years > 0 && 1+realTotal > 0 {
		realCAGR = math.Pow(1+realTotal, 1/years) - 1
	}
	return realTotal, realCAGR
}

// Deflator is the inflation window for an arbitrary nominal series (PRD-F11
// RF-38): whole months after month(from) through month(to), with 'to'
// clipped to the last day of the last published month.
type Deflator struct {
	Inflation  Inflation  `json:"inflation"`
	From       civil.Date `json:"from"`
	To         civil.Date `json:"to"` // effective (clipped) end
	Clipped    bool       `json:"clipped"`
	ClipReason string     `json:"clip_reason,omitempty"`
}

// Deflator computes the inflation accumulated between two dates, clipping
// the end to the last published month. The caller measures its nominal
// return over [From, To] and applies Deflate.
func (s *Service) Deflator(ctx context.Context, series string, from, to civil.Date) (*Deflator, error) {
	if series == "" {
		series = SeriesIPCA
	}
	months, err := s.monthlySeries(ctx, series)
	if err != nil {
		return nil, err
	}
	if len(months) == 0 {
		return nil, ErrNoInflation
	}
	lastPublished := months[len(months)-1].month
	d := &Deflator{From: from, To: to}
	if monthOf(to).After(lastPublished) {
		clipTo := lastDayOfMonth(lastPublished)
		if !clipTo.After(from) {
			return nil, fmt.Errorf("benchmarks: %s is published only through %s, before the window starts (%s)", series, lastPublished.Time().Format("2006-01"), from)
		}
		d.Clipped = true
		d.ClipReason = fmt.Sprintf("%s published through %s; window clipped from %s to %s", series, lastPublished.Time().Format("2006-01"), to, clipTo)
		d.To = clipTo
	}
	if d.Inflation, err = accumulate(months, series, d.From, d.To); err != nil {
		return nil, err
	}
	return d, nil
}

type monthPoint struct {
	month civil.Date // first day
	rate  float64    // percent in the month
}

func (s *Service) monthlySeries(ctx context.Context, series string) ([]monthPoint, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT date, value FROM reference_series WHERE series = ? ORDER BY date`, series)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []monthPoint
	for rows.Next() {
		var d string
		var v int64
		if err := rows.Scan(&d, &v); err != nil {
			return nil, err
		}
		date, _ := civil.Parse(d)
		out = append(out, monthPoint{month: monthOf(date), rate: float64(v) / math.Pow10(ValueScale)})
	}
	return out, rows.Err()
}

func monthOf(d civil.Date) civil.Date { return civil.Of(d.Year, d.Month, 1) }

func addMonths(m civil.Date, n int) civil.Date {
	t := m.Time().AddDate(0, n, 0)
	return civil.Of(t.Year(), t.Month(), 1)
}

func lastDayOfMonth(m civil.Date) civil.Date {
	t := m.Time().AddDate(0, 1, -1)
	return civil.Of(t.Year(), t.Month(), t.Day())
}

func expectedMonths(start, end civil.Date) int {
	if end.Before(start) {
		return 0
	}
	return (end.Year-start.Year)*12 + int(end.Month) - int(start.Month) + 1
}
