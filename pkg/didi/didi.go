// Package didi is the importable facade of Didi (PRD-F7 RF-22): a client
// over a local data directory, with the same operations and types as the
// CLI, the MCP server and the HTTP API. The market base is read-only here;
// administration (imports, events confirmation) stays in the CLI. The
// portfolio (PRD-F11) is readable and writable, because a platform in the
// same process needs to record movements.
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
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/screen"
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

	ScreenParams       = screen.Params
	ScreenResult       = screen.Result
	ScreenCriterion    = screen.Criterion
	ScreenOrder        = screen.Order
	ScreenRow          = screen.Row
	ScreenUniverse     = screen.Universe
	ScreenNotEvaluated = screen.NotEvaluated

	CompareParams  = benchmarks.CompareParams
	Comparison     = benchmarks.Comparison
	SeriesCoverage = benchmarks.SeriesCoverage
	RealParams     = benchmarks.RealParams
	RealReturn     = benchmarks.RealReturn

	Portfolio         = portfolio.Portfolio
	PortfoliosResult  = portfolio.PortfoliosResult
	Movement          = portfolio.Movement
	NewMovement       = portfolio.NewMovement
	MovementsParams   = portfolio.MovementsParams
	MovementsResult   = portfolio.MovementsResult
	PositionsParams   = portfolio.PositionsParams
	PositionsResult   = portfolio.PositionsResult
	Position          = portfolio.Position
	StatementParams   = portfolio.StatementParams
	StatementResult   = portfolio.StatementResult
	IncomeParams      = portfolio.IncomeParams
	IncomeResult      = portfolio.IncomeResult
	IncomeItem        = portfolio.IncomeItem
	PerformanceParams = portfolio.PerformanceParams
	PerformanceResult = portfolio.PerformanceResult
	PerformanceRow    = portfolio.PerformanceRow
	Flow              = portfolio.Flow
	CSVImportResult   = portfolio.CSVImportResult
	ImportParams      = portfolio.ImportParams
	PortfolioSummary  = portfolio.BookSummary
	SalesParams       = portfolio.SalesParams
	SalesResult       = portfolio.SalesResult
	SaleItem          = portfolio.SaleItem
	SalesMonth        = portfolio.SalesMonth
	SalesGroup        = portfolio.SalesGroup
	AssetClass        = portfolio.AssetClass
	ClassesResult     = portfolio.ClassesResult
)

// Movement types and cash modes of the portfolio (PRD-F11 §3.2, §10).
const (
	MovementBuy            = portfolio.TypeBuy
	MovementSell           = portfolio.TypeSell
	MovementSubscription   = portfolio.TypeSubscription
	MovementTransferIn     = portfolio.TypeTransferIn
	MovementTransferOut    = portfolio.TypeTransferOut
	MovementFractionSale   = portfolio.TypeFractionSale
	MovementIncomeReceived = portfolio.TypeIncomeReceived
	MovementDeposit        = portfolio.TypeDeposit
	MovementWithdrawal     = portfolio.TypeWithdrawal

	CashModeImplicit = portfolio.CashModeImplicit
	CashModeNone     = portfolio.CashModeNone

	ImportFormatDidi = portfolio.FormatDidi
	ImportFormatB3   = portfolio.FormatB3

	ClassAcao    = portfolio.ClassAcao
	ClassUnit    = portfolio.ClassUnit
	ClassBDR     = portfolio.ClassBDR
	ClassFII     = portfolio.ClassFII
	ClassFiagro  = portfolio.ClassFiagro
	ClassETF     = portfolio.ClassETF
	ClassCota    = portfolio.ClassCota
	ClassDireito = portfolio.ClassDireito
	ClassRecibo  = portfolio.ClassRecibo
	ClassBonus   = portfolio.ClassBonus
	ClassUnknown = portfolio.ClassUnknown
)

// Sentinel errors.
var (
	ErrRevisionChanged  = query.ErrRevisionChanged
	ErrBadCursor        = query.ErrBadCursor
	ErrUnadjustable     = events.ErrUnadjustable
	ErrAmbiguous        = analytics.ErrAmbiguous
	ErrNoData           = analytics.ErrNoData
	ErrNoPortfolio      = portfolio.ErrNotFound
	ErrNoMovements      = portfolio.ErrNoMovements
	ErrNoBenchmarkDates = benchmarks.ErrNoOverlap
	ErrNoInflation      = benchmarks.ErrNoInflation
)

// ParseDate accepts YYYY-MM-DD or AAAAMMDD.
func ParseDate(s string) (Date, error) { return civil.Parse(s) }

// Client is a handle on a Didi data directory. The market base is read-only
// through it; the portfolio can also be written (AddMovement and friends).
// Opening it migrates the schema when the base is from an older version.
type Client struct {
	db *store.DB
	qs *query.Service
	ev *events.Service
	an *analytics.Service
	sg *signals.Service
	sc *screen.Service
	bm *benchmarks.Service
	pf *portfolio.Service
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
	sg := signals.New(qs, ev)
	return &Client{db: db, qs: qs, ev: ev, an: analytics.New(qs, ev), sg: sg, sc: screen.New(qs, sg), bm: benchmarks.New(db, qs, ev), pf: portfolio.New(db)}, nil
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

// Screen lists the instruments whose signals satisfy the caller's criteria:
// one signal against one threshold per criterion, joined by AND, ordered by
// at most one signal (ADR-0001 rule 2-A). It declares the universe and counts
// the instruments it could not evaluate; it selects and recommends nothing.
// The signals of a (revision, day) stay in memory for the next screens.
func (c *Client) Screen(ctx context.Context, p ScreenParams) (*ScreenResult, error) {
	return c.sc.Compute(ctx, p)
}

// ParseScreenCriterion reads "signal>=0.05" into a criterion.
func ParseScreenCriterion(text string) (ScreenCriterion, error) { return screen.ParseCriterion(text) }

// ParseScreenOrder reads "signal:asc" or "signal:desc"; empty means the
// default alphabetical order (nil).
func ParseScreenOrder(text string) (*ScreenOrder, error) { return screen.ParseOrder(text) }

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

// --- portfolio (PRD-F11, ADR-0002) -------------------------------------------

// PortfolioSummary counts the book (portfolios, movements, dates): the block
// shown by `didi status`; never values.
func (c *Client) PortfolioSummary(ctx context.Context) (*PortfolioSummary, error) {
	return c.pf.Summary(ctx)
}

// Portfolios lists the portfolios.
func (c *Client) Portfolios(ctx context.Context) (*PortfoliosResult, error) {
	return c.pf.ListPortfolios(ctx)
}

// CreatePortfolio creates a named portfolio ("principal" is created on first use).
func (c *Client) CreatePortfolio(ctx context.Context, name, description string) (*Portfolio, error) {
	return c.pf.CreatePortfolio(ctx, name, description)
}

// AddMovement records one movement. The whole book is replayed inside the
// transaction: a movement that would break it (sale above the position, at
// any date) is rejected and nothing is written.
func (c *Client) AddMovement(ctx context.Context, n NewMovement) (*Movement, error) {
	return c.pf.Add(ctx, n)
}

// CancelMovement cancels a movement with a reason; nothing is deleted.
func (c *Client) CancelMovement(ctx context.Context, id int64, reason string) error {
	return c.pf.Cancel(ctx, id, reason)
}

// ImportPortfolioCSV imports movements from a CSV in the Didi format
// (atomic, idempotent by SHA-256, preserved under originals/portfolio).
func (c *Client) ImportPortfolioCSV(ctx context.Context, portfolioName, path, reason string) (*CSVImportResult, error) {
	return c.pf.ImportCSV(ctx, portfolioName, path, reason)
}

// Movements lists recorded movements.
func (c *Client) Movements(ctx context.Context, p MovementsParams) (*MovementsResult, error) {
	return c.pf.Movements(ctx, p)
}

// PortfolioPositions derives positions, average cost, valuation and cash on a date.
func (c *Client) PortfolioPositions(ctx context.Context, p PositionsParams) (*PositionsResult, error) {
	return c.pf.Positions(ctx, p)
}

// PortfolioStatement lists the book entries with the running cash.
func (c *Client) PortfolioStatement(ctx context.Context, p StatementParams) (*StatementResult, error) {
	return c.pf.Statement(ctx, p)
}

// PortfolioIncome lists estimated and recorded distributions.
func (c *Client) PortfolioIncome(ctx context.Context, p IncomeParams) (*IncomeResult, error) {
	return c.pf.Income(ctx, p)
}

// PortfolioPerformance derives TWR, MWR, risk and result components,
// optionally against a benchmark and deflated by the IPCA.
func (c *Client) PortfolioPerformance(ctx context.Context, p PerformanceParams) (*PerformanceResult, error) {
	return c.pf.Performance(ctx, p)
}

// ImportPortfolio imports movements from a file in the Didi CSV format or
// from a B3 investor-area extract (ImportFormatB3: Negociação or
// Movimentação, told apart by the header; the latter follows the
// reconciliation rules of PRD-F11 §7.4); atomic, idempotent by SHA-256.
func (c *Client) ImportPortfolio(ctx context.Context, p ImportParams) (*CSVImportResult, error) {
	return c.pf.Import(ctx, p)
}

// PortfolioSales lists the sales of a window by month and asset class with
// the realized result: an input for tax work, not a tax computation.
func (c *Client) PortfolioSales(ctx context.Context, p SalesParams) (*SalesResult, error) {
	return c.pf.Sales(ctx, p)
}

// PortfolioClasses classifies every ISIN in the book (rule or override).
func (c *Client) PortfolioClasses(ctx context.Context, portfolioName string) (*ClassesResult, error) {
	return c.pf.Classes(ctx, portfolioName)
}

// AssetClassOf classifies one instrument (ticker or ISIN).
func (c *Client) AssetClassOf(ctx context.Context, tickerOrISIN string) (*AssetClass, error) {
	return c.pf.ClassOf(ctx, tickerOrISIN)
}

// SetAssetClass fixes the class of an instrument; UnsetAssetClass removes the override.
func (c *Client) SetAssetClass(ctx context.Context, tickerOrISIN, class, note string) (*AssetClass, error) {
	return c.pf.SetClass(ctx, tickerOrISIN, class, note)
}

// UnsetAssetClass removes a class override, returning the class the rule gives.
func (c *Client) UnsetAssetClass(ctx context.Context, tickerOrISIN string) (*AssetClass, error) {
	return c.pf.UnsetClass(ctx, tickerOrISIN)
}
