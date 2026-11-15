// Package analytics joins the price core (raw or adjusted series) with the
// pure indicators package: one interpretation of "how much did it return"
// for every adapter (CLI, MCP, HTTP, Go package).
package analytics

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
)

// Sources.
const (
	SourceAdjusted = "adjusted"
	SourceRaw      = "raw"
)

// Params select the series and the computation.
type Params struct {
	CodNeg string
	TpMerc string
	CodBDI string
	From   civil.Date
	To     civil.Date
	// Source: adjusted (default) or raw.
	Source string
	// Mode of the adjustment when Source is adjusted: all (default) or stock.
	Mode string
	// Rolling adds the per-observation rows.
	Rolling bool
	indicators.Params
}

// Result is the answer.
type Result struct {
	Revision   int64            `json:"revision"`
	Source     string           `json:"source"`
	Mode       string           `json:"mode,omitempty"`
	Instrument query.Instrument `json:"instrument"`
	Requested  struct {
		From civil.Date `json:"from"`
		To   civil.Date `json:"to"`
	} `json:"requested"`
	// Covered is the stretch actually used: the requested window clipped to
	// the observations and, for the adjusted source, to the most recent
	// adjustable stretch.
	Covered struct {
		From civil.Date `json:"from"`
		To   civil.Date `json:"to"`
	} `json:"covered"`
	Clipped      bool               `json:"clipped"` // an earlier stretch of the window could not be adjusted and was left out (see ClipReason); a window that merely starts before the base is not clipped: compare Requested with Covered
	ClipReason   string             `json:"clip_reason,omitempty"`
	EventsUsed   int                `json:"events_used"`
	Unadjustable []events.Gap       `json:"unadjustable,omitempty"`
	Summary      indicators.Summary `json:"summary"`
	Rolling      []indicators.Row   `json:"rolling,omitempty"`
	Params       indicators.Params  `json:"params"`
	Notes        []string           `json:"notes"`
}

// Notes travel with every result.
var Notes = []string{
	"Indicators are statistics DERIVED on demand from the chosen series; they are not source data and change when the base or its events change (see 'revision').",
	"Source 'adjusted' uses prices adjusted backwards for confirmed corporate events; with mode 'all' cash distributions are included at GROSS value, so total_return approximates a pre-tax price+dividend return without reinvestment. It is NOT a net total return.",
	"Volatility is the sample standard deviation of daily log returns annualized by sqrt(252); CAGR uses calendar years (days/365.25).",
	"When 'clipped' is true the indicators cover only 'covered' (e.g. the most recent adjustable stretch), not the whole requested window.",
}

// ErrAmbiguous is returned when the ticker maps to more than one instrument.
var ErrAmbiguous = errors.New("analytics: ticker matches more than one instrument; pass codbdi")

// ErrNoData is returned when the instrument has no observation in the window.
var ErrNoData = errors.New("analytics: no observations in the requested window")

// Service binds the price core.
type Service struct {
	qs *query.Service
	ev *events.Service
}

// New builds the service.
func New(qs *query.Service, ev *events.Service) *Service { return &Service{qs: qs, ev: ev} }

// Compute runs the indicators.
func (s *Service) Compute(ctx context.Context, p Params) (*Result, error) {
	if p.CodNeg == "" {
		return nil, errors.New("analytics: codneg is required")
	}
	if p.Source == "" {
		p.Source = SourceAdjusted
	}
	if p.Source != SourceAdjusted && p.Source != SourceRaw {
		return nil, fmt.Errorf("analytics: source must be %q or %q", SourceAdjusted, SourceRaw)
	}
	if !p.From.IsZero() && !p.To.IsZero() && p.To.Before(p.From) {
		return nil, fmt.Errorf("analytics: 'to' (%s) is before 'from' (%s)", p.To, p.From)
	}
	filter := query.InstrumentFilter{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI}

	res := &Result{Source: p.Source, Notes: Notes}
	res.Requested.From, res.Requested.To = p.From, p.To

	var pts []indicators.Point
	switch p.Source {
	case SourceRaw:
		page, err := s.collectRaw(ctx, filter, p.From, p.To)
		if err != nil {
			return nil, err
		}
		if len(page.instruments) == 0 {
			return nil, fmt.Errorf("analytics: instrument %q not in the base", p.CodNeg)
		}
		if len(page.instruments) > 1 {
			return nil, ambiguous(page.instruments)
		}
		res.Instrument, res.Revision = page.instruments[0], page.revision
		for _, o := range page.items {
			pts = append(pts, indicators.Point{Date: o.TradeDate, Close: float64(o.Close) / 100})
		}
	default:
		if p.Mode == "" {
			p.Mode = events.ModeAll
		}
		res.Mode = p.Mode
		var all []events.AdjustedRow
		var page *events.AdjustedPage
		cursor := ""
		for {
			var err error
			page, err = s.ev.Adjusted(ctx, s.qs, events.AdjustParams{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI,
				From: p.From, To: p.To, Mode: p.Mode, Limit: query.MaxPageSize, Cursor: cursor})
			if err != nil {
				return nil, err
			}
			all = append(all, page.Items...)
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		if len(page.Instruments) == 0 {
			return nil, fmt.Errorf("analytics: instrument %q not in the base", p.CodNeg)
		}
		if len(page.Instruments) > 1 {
			return nil, ambiguous(page.Instruments)
		}
		res.Instrument, res.Revision = page.Instruments[0], page.Revision
		res.EventsUsed, res.Unadjustable = len(page.EventsUsed), page.Unadjustable
		// Keep only the most recent adjustable stretch.
		start := 0
		for i, r := range all {
			if !r.Adjustable {
				start = i + 1
			}
		}
		if start > 0 && start < len(all) {
			res.Clipped = true
			res.ClipReason = fmt.Sprintf("%d earlier observation(s) could not be adjusted (see unadjustable); indicators start at %s", start, all[start].TradeDate)
		}
		for _, r := range all[start:] {
			if r.AdjClose == nil {
				continue
			}
			c, err := strconv.ParseFloat(*r.AdjClose, 64)
			if err != nil {
				continue
			}
			pts = append(pts, indicators.Point{Date: r.TradeDate, Close: c})
		}
	}
	if len(pts) == 0 {
		return nil, ErrNoData
	}
	res.Params = p.Params
	res.Summary = indicators.Summarize(pts, p.Params)
	res.Covered.From, res.Covered.To = res.Summary.From, res.Summary.To
	if p.Rolling {
		res.Rolling = indicators.Roll(pts, p.Params)
	}
	return res, nil
}

type rawPage struct {
	instruments []query.Instrument
	items       []query.Observation
	revision    int64
}

func (s *Service) collectRaw(ctx context.Context, f query.InstrumentFilter, from, to civil.Date) (*rawPage, error) {
	out := &rawPage{}
	cursor := ""
	for {
		page, err := s.qs.History(ctx, query.HistoryParams{InstrumentFilter: f, From: from, To: to, Limit: query.MaxPageSize, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		out.instruments, out.revision = page.Instruments, page.Revision
		out.items = append(out.items, page.Items...)
		if page.NextCursor == "" {
			return out, nil
		}
		cursor = page.NextCursor
	}
}

func ambiguous(ins []query.Instrument) error {
	var parts []string
	for _, in := range ins {
		parts = append(parts, fmt.Sprintf("%s/%s/%s (%s)", in.CodNeg, in.TpMerc, in.CodBDI, in.Especi))
	}
	return fmt.Errorf("%w: %s", ErrAmbiguous, strings.Join(parts, ", "))
}
