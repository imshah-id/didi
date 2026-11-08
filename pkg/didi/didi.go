// Package didi is the importable facade of Didi (PRD-F7 RF-22): a read-only
// client over a local data directory, with the same operations and types as
// the CLI, the MCP server and the HTTP API. Administration (imports, events
// confirmation) stays in the CLI.
//
//	c, err := didi.Open("")            // "" = $DIDI_HOME or ~/.didi
//	defer c.Close()
//	page, err := c.History(ctx, didi.HistoryParams{InstrumentFilter: didi.InstrumentFilter{CodNeg: "PETR4"}})
//
// Stability: the package follows the module's semantic version starting at
// v0.4.0; incompatible changes bump the major version.
package didi

import (
	"context"
	"os"
	"path/filepath"

	"github.com/phbpx/didi/internal/analytics"
	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/signals"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Re-exported types, so callers never import internal packages.
type (
	Date  = civil.Date
	Cents = dec.Cents

	InstrumentFilter = query.InstrumentFilter
	Instrument       = query.Instrument
	Observation      = query.Observation
	SearchParams     = query.SearchParams
	SearchResult     = query.SearchResult
	HistoryParams    = query.HistoryParams
	HistoryPage      = query.HistoryPage
	LatestResult     = query.LatestResult
	CoverageParams   = query.CoverageParams
	CoverageResult   = query.CoverageResult
	ImportsParams    = query.ImportsParams
	ImportsResult    = query.ImportsResult
	Status           = query.Status

	Event          = events.Event
	EventsParams   = events.ListParams
	EventsResult   = events.ListResult
	EventsCoverage = events.Coverage
	AdjustParams   = events.AdjustParams
	AdjustedPage   = events.AdjustedPage
	AdjustedRow    = events.AdjustedRow

	IndicatorParams  = analytics.Params
	IndicatorsResult = analytics.Result
	Summary          = indicators.Summary
	RollingRow       = indicators.Row

	SignalsParams = signals.Params
	SignalsResult = signals.Result
	Signal        = signals.Signal

	CompareParams  = benchmarks.CompareParams
	Comparison     = benchmarks.Comparison
	SeriesCoverage = benchmarks.SeriesCoverage
	RealParams     = benchmarks.RealParams
	RealReturn     = benchmarks.RealReturn
)

// Sentinel errors.
var (
	ErrRevisionChanged = query.ErrRevisionChanged
	ErrBadCursor       = query.ErrBadCursor
	ErrUnadjustable    = events.ErrUnadjustable
	ErrAmbiguous       = analytics.ErrAmbiguous
	ErrNoData          = analytics.ErrNoData
)

// ParseDate accepts YYYY-MM-DD or AAAAMMDD.
func ParseDate(s string) (Date, error) { return civil.Parse(s) }

// Client is a read-only handle on a Didi data directory.
type Client struct {
	db *store.DB
	qs *query.Service
	ev *events.Service
	an *analytics.Service
	sg *signals.Service
	bm *benchmarks.Service
}

// Open opens the data directory (default: $DIDI_HOME or ~/.didi). The
// database schema is migrated if needed, like the CLI does.
func Open(dir string) (*Client, error) {
	if dir == "" {
		dir = os.Getenv("DIDI_HOME")
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(home, ".didi")
	}
	db, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	qs, ev := query.New(db), events.New(db)
	return &Client{db: db, qs: qs, ev: ev, an: analytics.New(qs, ev), sg: signals.New(qs, ev), bm: benchmarks.New(db, qs, ev)}, nil
}

// Close releases the database.
func (c *Client) Close() error { return c.db.Close() }

// Dir is the data directory in use.
func (c *Client) Dir() string { return c.db.Dir }

// Revision is the current base revision.
func (c *Client) Revision(ctx context.Context) (int64, error) { return c.qs.Revision(ctx) }

// Status summarises the base.
func (c *Client) Status(ctx context.Context) (*Status, error) { return c.qs.Status(ctx, civil.Today()) }

// SearchInstruments finds instruments.
func (c *Client) SearchInstruments(ctx context.Context, p SearchParams) (*SearchResult, error) {
	return c.qs.SearchInstruments(ctx, p)
}

// History returns the raw daily series.
func (c *Client) History(ctx context.Context, p HistoryParams) (*HistoryPage, error) {
	return c.qs.History(ctx, p)
}

// Latest returns the last observation per ticker.
func (c *Client) Latest(ctx context.Context, codnegs []string, f InstrumentFilter) (*LatestResult, error) {
	return c.qs.Latest(ctx, codnegs, f)
}

// Coverage reports what the quote base holds.
func (c *Client) Coverage(ctx context.Context, p CoverageParams) (*CoverageResult, error) {
	return c.qs.Coverage(ctx, p)
}

// EventsCoverage reports what the events base holds.
func (c *Client) EventsCoverage(ctx context.Context) (*EventsCoverage, error) {
	return c.ev.EventsCoverage(ctx)
}

// Imports lists import history.
func (c *Client) Imports(ctx context.Context, p ImportsParams) (*ImportsResult, error) {
	return c.qs.ListImports(ctx, p)
}

// Events lists corporate events.
func (c *Client) Events(ctx context.Context, p EventsParams) (*EventsResult, error) {
	return c.ev.List(ctx, p)
}

// Adjusted returns the event-adjusted series.
func (c *Client) Adjusted(ctx context.Context, p AdjustParams) (*AdjustedPage, error) {
	return c.ev.Adjusted(ctx, c.qs, p)
}

// Indicators computes returns, volatility, drawdown and moving averages.
func (c *Client) Indicators(ctx context.Context, p IndicatorParams) (*IndicatorsResult, error) {
	return c.an.Compute(ctx, p)
}

// Signals returns dated factual conditions of an instrument (ADR-0001: facts,
// never recommendations).
func (c *Client) Signals(ctx context.Context, p SignalsParams) (*SignalsResult, error) {
	return c.sg.Compute(ctx, p)
}

// Compare measures an instrument against a benchmark (CDI, SELIC or an ETF
// proxy such as BOVA11) on their common dates.
func (c *Client) Compare(ctx context.Context, p CompareParams) (*Comparison, error) {
	return c.bm.Compare(ctx, p)
}

// RatesCoverage lists the reference series (CDI, SELIC, IPCA) in the base.
func (c *Client) RatesCoverage(ctx context.Context) ([]SeriesCoverage, error) {
	return c.bm.Coverage(ctx)
}

// RealReturn deflates an instrument's nominal return by the IPCA over whole
// months (clipped to the last published month).
func (c *Client) RealReturn(ctx context.Context, p RealParams) (*RealReturn, error) {
	return c.bm.RealReturn(ctx, p)
}
