// Package mcpserver exposes the query core over the Model Context Protocol.
//
// It is a thin adapter: every tool maps 1:1 to a query.Service method, and the
// semantic caveats from query.Notes are repeated in each tool description
// because the description is the only context an assistant has when it reads
// the numbers.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/phbpx/didi/internal/analytics"
	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/screen"
	"github.com/phbpx/didi/internal/signals"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// AdviceCaveat implements ADR-0001: Didi states facts and derived statistics,
// never recommendations. It goes into the server instructions and into the
// tools an assistant would reach for when asked "should I buy?".
const AdviceCaveat = "NO RECOMMENDATIONS: Didi does not recommend buying, selling or holding anything, and nothing it returns is a buy/sell signal. " +
	"If the user asks whether to buy or sell, present the facts (prices, events, indicators) and state plainly that any conclusion is yours, not the system's, that it is not investment advice and does not replace a licensed professional (Brazilian CVM rules apply to recommendations made to others)."

// EventCaveats travel with the events and adjusted-series tools.
var EventCaveats = "EVENT SEMANTICS: " + strings.Join([]string{
	"Events with status 'proposto' were suggested by a price-jump detector and are NOT applied to adjusted series until a person confirms them.",
	"Type 'provento_dinheiro' is a cash distribution whose kind (dividend vs. JCP) the source did not state; values are GROSS per unit, before tax.",
	"The adjusted series is a DERIVED view recomputed from confirmed events; it changes with the base 'revision'. No reinvestment, no tax: it is not total return.",
	"Cash-event coverage from the CVM starts in October 2022; earlier periods are covered only by manual entries.",
	ManualEventsNote,
}, " ")

// ManualEventsNote (PRD-F12 §5) keeps an assistant from reading "no
// automatic source" as "not supported": FII, BDR and ETF distributions enter
// the base through the F6.2 CSV import, which is a CLI command, not a tool.
const ManualEventsNote = "Distributions of FIIs, BDRs and ETFs have NO automatic source: they exist in the base only if the user imported them (CLI: `didi events import-csv FILE --reason R`). " +
	"For those instruments, no events means 'not imported', not 'paid nothing'; say so instead of calling them unsupported."

// ScreenReporting is the duty that goes with screen_signals (ADR-0001 rule
// 2-A, items 1 and 4). It is a block of its own, at the end of the
// description, because a sentence in the middle was skipped in practice: an
// assistant built a portfolio from the rows without saying what had been
// looked at or left out (PRD-F12, second MCP script, 15/11/2026).
const ScreenReporting = "REPORTING IS MANDATORY, every time you use a result of this tool, including when you go on to build a shortlist, an allocation or a portfolio from it. Your answer to the user MUST contain: " +
	"(1) the 'summary' of the result, restated in the user's language: how many instruments were looked at and how that universe was defined, how many satisfy the criteria, and how many could NOT be evaluated and why (they neither pass nor fail: absence is not zero); " +
	"(2) the criteria used, saying whether each number came from the user or is your own assumption; " +
	"(3) that the result is the set that satisfies those criteria, in the order asked, NOT a selection, a ranking of quality or a portfolio: choosing among the rows, weighing them and concluding is yours, not the system's (ADR-0001 rule 2-A). " +
	"An answer that shows tickers obtained here without (1) hides what was left out and is incomplete. If you call the tool more than once, report (1) for the call that defined the candidates."

// Caveats is the semantic preamble shared by the price-returning tools.
var Caveats = "IMPORTANT SEMANTICS: " + strings.Join(query.Notes, " ")

// PortfolioCaveat travels with the portfolio tools (ADR-0002 D4, decorrência b).
const PortfolioCaveat = "PORTFOLIO SEMANTICS: these are the user's own records (movements they typed or imported), not broker data, and everything else is DERIVED from them plus the confirmed corporate events of the base. " +
	"Estimates and assumptions are declared and must be repeated to the user: income estimated from events × position (estimated=true), IMPLICIT deposits recorded to cover purchases without cash balance (flows with implicit=true), fees missing when not informed, stale quotes (stale_days), bonus events without a declared value. " +
	"The average cost is the portfolio's, not necessarily the tax one. Didi does not assess tax and this is not a tax computation (ADR-0002). " +
	"This is personal financial data: do not repeat it beyond what the user asked, and never infer advice from it."

// New builds an MCP server bound to svc. Run it with server.Run(ctx, transport).
// pf may be nil: then the portfolio tools are not registered (`didi mcp
// --no-portfolio`, ADR-0002 D4).
func New(svc *query.Service, ev *events.Service, bm *benchmarks.Service, pf *portfolio.Service, version string) *mcp.Server {
	instructions := "Didi serves a LOCAL base of B3 (Brazilian exchange) daily historical quotes imported from COTAHIST files. " +
		"Coverage depends on what the user has imported: always check get_coverage or the 'instruments' field of a response before concluding that data does not exist. " +
		Caveats + " " + ManualEventsNote + " " + AdviceCaveat
	if pf != nil {
		instructions += " The user's portfolio (movements they recorded) is available through the get_portfolio_* tools; " + PortfolioCaveat
	}
	s := mcp.NewServer(&mcp.Implementation{
		Name:    "didi",
		Title:   "Didi — B3 historical quotes",
		Version: version,
	}, &mcp.ServerOptions{Instructions: instructions})
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}

	addTool(s, &mcp.Tool{
		Name:        "search_instruments",
		Title:       "Search instruments",
		Annotations: readOnly,
		Description: "Find instruments (ticker + market + BDI code) observed in the base. 'text' matches a ticker prefix (PETR), a substring of the company short name (PETROBRAS) or an exact ISIN. " +
			"The same ticker can appear more than once with different BDI codes (e.g. 02 = standard lot, 96 = odd lot, 12 = real-estate fund); they are different series. " +
			"Returns first/last observed date and row count per instrument, plus 'total_matching'. Results are paginated: follow 'next_cursor' with the same arguments. " +
			"To answer 'how many' or 'which kinds' questions, use 'group_by' (codbdi, especi or codbdi,especi) instead of listing: it returns counts per group and no instrument rows.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, *query.SearchResult, error) {
		out, err := svc.SearchInstruments(ctx, query.SearchParams{
			Text: in.Text, TpMerc: in.TpMerc, CodBDI: in.CodBDI, Limit: in.Limit, Cursor: in.Cursor, GroupBy: in.GroupBy})
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_price_history",
		Title:       "Get daily price history",
		Annotations: readOnly,
		Description: "Daily open/high/low/average/close, best bid/ask, number of trades, quantity and financial volume for one ticker between 'from' and 'to' (inclusive, YYYY-MM-DD). " +
			"Results are ordered by date then instrument and paginated: when 'next_cursor' is present, call again with the same arguments plus 'cursor' to continue; never assume a page is the whole series. " +
			"A cursor is bound to the base 'revision'; if the base changed you get an error and must restart. " +
			"An empty 'instruments' list means the ticker is unknown to the base; a non-empty list with empty 'items' means no observations in that range. " +
			Caveats,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in historyIn) (*mcp.CallToolResult, *query.HistoryPage, error) {
		p := query.HistoryParams{
			InstrumentFilter: query.InstrumentFilter{CodNeg: in.CodNeg, TpMerc: in.TpMerc, CodBDI: in.CodBDI},
			Limit:            in.Limit, Cursor: in.Cursor,
		}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := svc.History(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_latest_quotes",
		Title:       "Get latest quotes",
		Annotations: readOnly,
		Description: "The most recent observation IN THE BASE for each ticker, always with its date. This is the last imported trading day, not necessarily the last trading day on the exchange: compare 'trade_date' with today before calling it 'current'. " +
			"Tickers not found are listed in 'not_found'. " + Caveats,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in latestIn) (*mcp.CallToolResult, *query.LatestResult, error) {
		if len(in.CodNegs) == 0 {
			return nil, nil, errors.New("codnegs must contain at least one ticker")
		}
		out, err := svc.Latest(ctx, in.CodNegs, query.InstrumentFilter{TpMerc: in.TpMerc, CodBDI: in.CodBDI})
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_coverage",
		Title:       "Get coverage",
		Annotations: readOnly,
		Description: "What the base holds: number of instruments and observations, first and last date, and row counts per year (or per month with granularity='month'). " +
			"With 'codneg', also per-instrument buckets for that ticker. " +
			"A count of observed dates does not prove that every expected trading session is present.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in coverageIn) (*mcp.CallToolResult, *coverageOut, error) {
		out, err := svc.Coverage(ctx, query.CoverageParams{
			InstrumentFilter: query.InstrumentFilter{CodNeg: in.CodNeg, TpMerc: in.TpMerc, CodBDI: in.CodBDI},
			Granularity:      query.Granularity(in.Granularity),
		})
		if err != nil {
			return nil, nil, err
		}
		evc, err := ev.EventsCoverage(ctx)
		if err != nil {
			return nil, nil, err
		}
		rates, err := bm.Coverage(ctx)
		if err != nil {
			return nil, nil, err
		}
		cov := &coverageOut{CoverageResult: *out, Events: evc, Rates: rates}
		if pf != nil {
			if cov.Portfolio, err = pf.Summary(ctx); err != nil {
				return nil, nil, err
			}
		}
		return nil, cov, nil
	})

	addTool(s, &mcp.Tool{
		Name:        "get_corporate_events",
		Title:       "Get corporate events",
		Annotations: readOnly,
		Description: "Corporate events (cash distributions and share-count changes) for a ticker or ISIN, oldest com date first: type, status, approval/com/ex/payment dates, gross value per unit or quantity factor (new = old * factor_num / factor_den), source and provenance. " +
			"By default returns 'confirmado' and 'proposto'; pass statuses to include 'cancelado' (superseded by a newer filing) or 'rejeitado'. " +
			"An empty 'isins' list with a ticker means the ticker is unknown to the base. Paginate with 'after_id'. " + EventCaveats,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in corpEventsIn) (*mcp.CallToolResult, *events.ListResult, error) {
		if in.CodNeg == "" && in.ISIN == "" {
			return nil, nil, errors.New("codneg or isin is required")
		}
		p := events.ListParams{CodNeg: in.CodNeg, ISIN: in.ISIN, Types: in.Types, Statuses: in.Statuses, Limit: in.Limit, AfterID: in.AfterID}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := ev.List(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_adjusted_history",
		Title:       "Get event-adjusted price history",
		Annotations: readOnly,
		Description: "Daily series of a ticker with prices adjusted backwards for confirmed corporate events, returning per row the cumulative 'factor', adjusted open/high/low/average/close/bid/ask and adjusted quantity, plus the raw fields. " +
			"The header lists 'events_used' and 'unadjustable' stretches (rows there have adjustable=false and no adjusted prices); 'strict' turns any such stretch into an error. " +
			"mode='all' (default) applies share-count events AND cash distributions (market-standard adjusted close); mode='stock' applies only share-count events. " +
			"Paginated like get_price_history (follow next_cursor; bound to 'revision'). Use get_price_history for the raw, as-traded series. " + EventCaveats + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in adjustedIn) (*mcp.CallToolResult, *events.AdjustedPage, error) {
		p := events.AdjustParams{CodNeg: in.CodNeg, TpMerc: in.TpMerc, CodBDI: in.CodBDI, Mode: in.Mode, Strict: in.Strict, Limit: in.Limit, Cursor: in.Cursor}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := ev.Adjusted(ctx, svc, p)
		if err != nil {
			return nil, nil, err
		}
		return nil, out, nil
	})

	an := analytics.New(svc, ev)
	addTool(s, &mcp.Tool{
		Name:        "get_indicators",
		Title:       "Get return and risk indicators",
		Annotations: readOnly,
		Description: "Return and risk indicators of one ticker over a window, computed in one call instead of downloading the series: total return, CAGR, annualized volatility, max drawdown (with peak/trough dates), high/low, best/worst day; optionally rolling rows with SMA/EMA, rolling volatility and drawdown. " +
			"source='adjusted' (default) uses the event-adjusted series (mode 'all' = share-count events + gross cash distributions, so total_return ≈ pre-tax price+dividend return without reinvestment; mode 'stock' = share-count events only); source='raw' uses as-traded prices. " +
			"ALWAYS report 'source', 'covered' (the stretch actually used; 'clipped' says it is shorter than requested), 'events_used' and 'revision'. A ticker with more than one series (BDI) needs 'codbdi'. " + EventCaveats + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in indicatorsIn) (*mcp.CallToolResult, *analytics.Result, error) {
		p := analytics.Params{CodNeg: in.CodNeg, TpMerc: in.TpMerc, CodBDI: in.CodBDI, Source: in.Source, Mode: in.Mode, Rolling: in.Rolling,
			Params: indicators.Params{Windows: in.Windows, VolWindow: in.VolWindow}}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := an.Compute(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "list_imports",
		Title:       "List imports",
		Annotations: readOnly,
		Description: "History of COTAHIST file imports, newest first: file name, SHA-256, file generation date, status (completed/failed/noop), base revision after the import, and record counts (accepted, duplicated, conflicted, out_of_scope). " +
			"'open_conflicts' > 0 means the file disagreed with data already in the base and the user has not decided which to keep. " +
			"Importing is done by the user through the CLI; this server is read-only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in importsIn) (*mcp.CallToolResult, *query.ImportsResult, error) {
		out, err := svc.ListImports(ctx, query.ImportsParams{Status: in.Status, Limit: in.Limit, BeforeID: in.BeforeID})
		return nil, out, err
	})

	sg := signals.New(svc, ev)
	addTool(s, &mcp.Tool{
		Name:        "get_signals",
		Title:       "Get dated factual signals",
		Annotations: readOnly,
		Description: "Factual, dated conditions of one ticker, each with value, unit, as_of date, window and source: last_close, days_since_last_observation, return_21d/63d/126d/252d/ytd, distance_from_sma_21/50/200, realized_volatility_21d/63d, drawdown_from_peak (with peak date), distance_from_52w_high/low and at_52w_high/low, median_volume_21d (financial volume), trailing_distributions_12m, distributions_count_12m, trailing_yield_12m, last_distribution, upcoming_payments. " +
			"Signals that cannot be computed are listed in 'unavailable' with the reason. Names describe conditions, never actions; do not combine them into a verdict, a score or a 'buy/sell signal' — report them as facts with their dates. " +
			"Returns/averages/volatility/drawdown come from the event-adjusted series; prices, 52-week extremes and yield from raw prices. A ticker with more than one series (BDI) needs 'codbdi'. " + ManualEventsNote + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in signalsIn) (*mcp.CallToolResult, *signals.Result, error) {
		p := signals.Params{CodNeg: in.CodNeg, TpMerc: in.TpMerc, CodBDI: in.CodBDI}
		var err error
		if p.Today, err = optDate(in.Today, "today"); err != nil {
			return nil, nil, err
		}
		out, err := sg.Compute(ctx, p)
		return nil, out, err
	})

	sc := screen.New(svc, sg)
	addTool(s, &mcp.Tool{
		Name:        "screen_signals",
		Title:       "Find instruments by signal criteria",
		Annotations: readOnly,
		Description: "Instruments whose dated signals satisfy criteria GIVEN BY THE CALLER, with their values, the universe that was looked at and the instruments that could not be evaluated. Use it for 'which tickers are in this condition?' instead of calling get_signals ticker by ticker or picking tickers from memory. " +
			"Each criterion compares ONE signal with ONE number using >=, <=, >, < or =; criteria are joined by AND. There is no OR, no arithmetic between signals and no weighting. The result is alphabetical by ticker unless 'order_by' names ONE signal with 'direction' asc or desc. " +
			"Signals accepted: " + strings.Join(signals.Scalar, ", ") + ". Ratios are fractions (a 5% yield or return is 0.05); median_volume_21d and prices are in BRL; at_52w_high/low are 0 or 1. " +
			"The base holds NO built-in thresholds, criteria or lists: the numbers must come from the user, or you must state them as your own assumption before using them. " +
			"Default universe: cash market, round lot (codbdi 02), last observation within 5 weekdays of the last trading day of the base; change it with 'codbdi', 'tickers' or 'max_stale_days'. " +
			"Rows carry last_close, median_volume_21d and distributions_count_12m as context: read a yield together with them. Paginated: follow 'next_cursor' with the same arguments. " +
			"The base has no sector classification and no fundamentals, so sector diversification and the sustainability of a distribution cannot be checked here; say so if the user's goal depends on them. " +
			"Before relying on trailing_yield_12m, call get_coverage: when its events block reports 'acts_with_several_form_versions' above zero, the same distribution may be counted twice, so check the events of the instruments you keep with get_corporate_events. " +
			ScreenReporting + " " +
			ManualEventsNote + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in screenIn) (*mcp.CallToolResult, *screen.Result, error) {
		p := screen.Params{TpMerc: in.TpMerc, CodBDI: in.CodBDI, Tickers: in.Tickers, MaxStaleDays: in.MaxStaleDays, Limit: in.Limit, Cursor: in.Cursor}
		for _, c := range in.Criteria {
			p.Criteria = append(p.Criteria, screen.Criterion{Signal: c.Signal, Op: c.Op, Value: c.Value})
		}
		if in.OrderBy != "" || in.Direction != "" {
			p.Order = &screen.Order{Signal: in.OrderBy, Direction: strings.ToLower(in.Direction)}
		}
		var err error
		if p.Today, err = optDate(in.Today, "today"); err != nil {
			return nil, nil, err
		}
		out, err := sc.Compute(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "compare_with_benchmark",
		Title:       "Compare with a benchmark",
		Annotations: readOnly,
		Description: "Asset versus benchmark on their common dates: total return, CAGR, volatility and max drawdown of each leg, excess return (difference), relative return (compounded), excess CAGR, beta and correlation of daily returns. " +
			"Benchmarks: 'CDI' or 'SELIC' (index accumulated from Banco Central daily rates, gross), or a ticker of the base used as an index proxy — BOVA11 (default) stands for the Ibovespa, SMAL11 for Small Caps, IVVB11 for the S&P 500 in BRL; ETF proxies differ from the official index by fees and tracking, and the response says so in 'benchmark.describes'. " +
			"The asset leg uses the event-adjusted series unless source='raw'. ALWAYS report 'observations', the effective 'from'/'to' and the proxy caveat. " +
			"If the CDI leg is missing, the user has to run `didi update --rates`. " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in compareIn) (*mcp.CallToolResult, *benchmarks.Comparison, error) {
		p := benchmarks.CompareParams{CodNeg: in.CodNeg, TpMerc: in.TpMerc, CodBDI: in.CodBDI, Benchmark: in.Benchmark, Source: in.Source}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := bm.Compare(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_real_return",
		Title:       "Get inflation-deflated (real) return",
		Annotations: readOnly,
		Description: "Nominal and real (IPCA-deflated) total return and CAGR of one ticker over a window: real = (1 + nominal) / (1 + accumulated IPCA) − 1. " +
			"Inflation is accumulated over WHOLE months, from the month after 'from' through the month of 'to'; when 'to' is in a month whose IPCA is not yet published the window is clipped to the last published month and 'clipped' is true — ALWAYS report the effective 'from'/'to', the months accumulated and the clipping. " +
			"The nominal leg is the event-adjusted series (mode all) unless source='raw'. Gross, no tax, no reinvestment. If the IPCA series is missing, the user has to run `didi rates update`. " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in realIn) (*mcp.CallToolResult, *benchmarks.RealReturn, error) {
		p := benchmarks.RealParams{CodNeg: in.CodNeg, TpMerc: in.TpMerc, CodBDI: in.CodBDI, Source: in.Source}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := bm.RealReturn(ctx, p)
		return nil, out, err
	})

	if pf != nil {
		addPortfolioTools(s, pf, readOnly)
	}
	return s
}

// addPortfolioTools registers the read-only portfolio tools (PRD-F11 §6.3).
func addPortfolioTools(s *mcp.Server, pf *portfolio.Service, readOnly *mcp.ToolAnnotations) {
	addTool(s, &mcp.Tool{
		Name:        "get_portfolio_positions",
		Title:       "Get portfolio positions",
		Annotations: readOnly,
		Description: "Positions of one of the user's portfolios on a date (default: last observation in the base): per ISIN the current ticker, quantity, total cost, the portfolio's average price, pending fractions, last close with its date and stale_days, market value, unrealized and realized result, income (estimated and recorded), events applied; plus cash, totals, the external flows (explicit and IMPLICIT deposits, withdrawals, in-kind transfers) and warnings. " +
			"Portfolio names come from get_coverage's 'portfolio' block or from the user; empty = 'principal'. ALWAYS report 'warnings', implicit flows and estimated income as such. " + PortfolioCaveat + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in pfPositionsIn) (*mcp.CallToolResult, *portfolio.PositionsResult, error) {
		p := portfolio.PositionsParams{Portfolio: in.Portfolio}
		var err error
		if p.At, err = optDate(in.At, "at"); err != nil {
			return nil, nil, err
		}
		out, err := pf.Positions(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_portfolio_performance",
		Title:       "Get portfolio performance",
		Annotations: readOnly,
		Description: "Return of a portfolio over a window: TWR (daily chaining, external flows at the start of the day), MWR (annual XIRR; 'mwr_note' when it cannot be solved), CAGR/volatility/drawdown of the TWR index, the R$ result split into realized, income and unrealized (residual), start/end values and the flows. " +
			"Optional 'benchmark' (CDI, SELIC or a ticker such as BOVA11) compares the TWR index on common dates with the conventions of compare_with_benchmark; 'real' deflates it by the IPCA over whole months with the conventions of get_real_return (clipped to the last published month). " +
			"'cash_mode' = 'implicit' (default: positions + cash at 0%, implicit deposits as flows) or 'none' (assets only: purchases are inflows, sales and distributions outflows). 'rolling' adds the daily rows (can be large). " +
			"ALWAYS report the effective 'from'/'to', the cash mode, implicit deposits, estimated income and warnings. " + PortfolioCaveat + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in pfPerformanceIn) (*mcp.CallToolResult, *portfolio.PerformanceResult, error) {
		p := portfolio.PerformanceParams{Portfolio: in.Portfolio, Benchmark: in.Benchmark, Real: in.Real, Rolling: in.Rolling, CashMode: in.CashMode}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := pf.Performance(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_portfolio_income",
		Title:       "Get portfolio income",
		Annotations: readOnly,
		Description: "Cash distributions credited to a portfolio in a window, one item per event or recorded receipt: ticker, type (dividendo, jcp, rendimento, provento_dinheiro, provento_recebido), credit date, quantity on the com date, gross value per unit, gross, withholding (IRRF on JCP by the dated table), net, estimated or recorded, and superseded estimates (listed, not counted). " +
			"'by' = month, type or isin adds 'groups' with sums. Dividends and FII income are GROSS; JCP is net of IRRF only. " + PortfolioCaveat + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in pfIncomeIn) (*mcp.CallToolResult, *portfolio.IncomeResult, error) {
		p := portfolio.IncomeParams{Portfolio: in.Portfolio, By: in.By}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := pf.Income(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_portfolio_statement",
		Title:       "Get portfolio statement",
		Annotations: readOnly,
		Description: "Chronological book of a portfolio in a window: movements as recorded, stock events applied on their ex date (with fractions), income credits (estimated=true when derived from events) and cash flows (implicit=true when recorded by Didi), each with the quantity and cash deltas and the running cash balance. " +
			"Use it to explain a position or a number from the other tools. " + PortfolioCaveat + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in pfStatementIn) (*mcp.CallToolResult, *portfolio.StatementResult, error) {
		p := portfolio.StatementParams{Portfolio: in.Portfolio}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := pf.Statement(ctx, p)
		return nil, out, err
	})

	addTool(s, &mcp.Tool{
		Name:        "get_portfolio_sales",
		Title:       "Get portfolio sales by month and class",
		Annotations: readOnly,
		Description: "Sales of a portfolio in a window (year, or from/to), one item per sale with gross, fees as informed, net, average cost written off and realized result, summed by month and by asset class (acao, unit, bdr, fii, fiagro, etf, cota, direito, recibo, bonus, desconhecida). " +
			"This is an INPUT for the person's own tax work, NOT a tax computation: Didi does not know totals across brokers, exemptions, loss carry-forward or day-trade rules (ADR-0002). Classes come from the especi/BDI history of the ISIN unless the person fixed them (class_source=override); 'cota' means the base cannot tell FII, Fiagro and ETF apart. " + PortfolioCaveat + " " + AdviceCaveat,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in pfSalesIn) (*mcp.CallToolResult, *portfolio.SalesResult, error) {
		p := portfolio.SalesParams{Portfolio: in.Portfolio, Year: in.Year}
		var err error
		if p.From, err = optDate(in.From, "from"); err != nil {
			return nil, nil, err
		}
		if p.To, err = optDate(in.To, "to"); err != nil {
			return nil, nil, err
		}
		out, err := pf.Sales(ctx, p)
		return nil, out, err
	})
}

// Run serves over stdio until ctx is cancelled or the client disconnects.
func Run(ctx context.Context, svc *query.Service, ev *events.Service, bm *benchmarks.Service, pf *portfolio.Service, version string) error {
	return New(svc, ev, bm, pf, version).Run(ctx, &mcp.StdioTransport{})
}

// --- tool inputs -----------------------------------------------------------

type searchIn struct {
	Text    string `json:"text,omitempty" jsonschema:"Ticker prefix, short-name substring or exact ISIN. Empty lists everything (up to limit)."`
	TpMerc  string `json:"tpmerc,omitempty" jsonschema:"Market type code, e.g. 010 = cash market."`
	CodBDI  string `json:"codbdi,omitempty" jsonschema:"BDI code, e.g. 02 standard lot, 12 real-estate fund, 14 ETF/other funds, 96 odd lot."`
	Limit   int    `json:"limit,omitempty" jsonschema:"Instruments per page (default 50, max 500)."`
	Cursor  string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous page's next_cursor."`
	GroupBy string `json:"group_by,omitempty" jsonschema:"Aggregate instead of listing: codbdi, especi or codbdi,especi. Returns 'groups' with counts and date ranges."`
}

type historyIn struct {
	CodNeg string `json:"codneg" jsonschema:"Ticker, e.g. PETR4."`
	TpMerc string `json:"tpmerc,omitempty" jsonschema:"Market type filter (default: all markets in the base)."`
	CodBDI string `json:"codbdi,omitempty" jsonschema:"BDI filter; use when the ticker has more than one series."`
	From   string `json:"from,omitempty" jsonschema:"First date, inclusive, YYYY-MM-DD. Empty = from the first observation."`
	To     string `json:"to,omitempty" jsonschema:"Last date, inclusive, YYYY-MM-DD. Empty = to the last observation."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Rows per page (default 500, max 5000)."`
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous page's next_cursor."`
}

type latestIn struct {
	CodNegs []string `json:"codnegs" jsonschema:"Tickers to look up."`
	TpMerc  string   `json:"tpmerc,omitempty" jsonschema:"Market type filter."`
	CodBDI  string   `json:"codbdi,omitempty" jsonschema:"BDI filter."`
}

type coverageIn struct {
	CodNeg      string `json:"codneg,omitempty" jsonschema:"Ticker to detail; empty for the whole base."`
	TpMerc      string `json:"tpmerc,omitempty" jsonschema:"Market type filter."`
	CodBDI      string `json:"codbdi,omitempty" jsonschema:"BDI filter."`
	Granularity string `json:"granularity,omitempty" jsonschema:"'year' (default) or 'month'."`
}

type importsIn struct {
	Status   string `json:"status,omitempty" jsonschema:"completed, failed or noop; empty for all."`
	Limit    int    `json:"limit,omitempty" jsonschema:"Rows per page (default 50)."`
	BeforeID int64  `json:"before_id,omitempty" jsonschema:"Return imports with id lower than this (from next_before_id)."`
}

type corpEventsIn struct {
	CodNeg   string   `json:"codneg,omitempty" jsonschema:"Ticker; resolved to the ISINs observed for it."`
	ISIN     string   `json:"isin,omitempty" jsonschema:"ISIN (BR...), alternative to codneg."`
	From     string   `json:"from,omitempty" jsonschema:"Com date >= YYYY-MM-DD."`
	To       string   `json:"to,omitempty" jsonschema:"Com date <= YYYY-MM-DD."`
	Types    []string `json:"types,omitempty" jsonschema:"Filter: dividendo, jcp, rendimento, provento_dinheiro, desdobramento, grupamento, bonificacao."`
	Statuses []string `json:"statuses,omitempty" jsonschema:"Filter: confirmado, proposto, cancelado, rejeitado (default confirmado+proposto)."`
	Limit    int      `json:"limit,omitempty" jsonschema:"Rows per page (default 200)."`
	AfterID  int64    `json:"after_id,omitempty" jsonschema:"Return events with id greater than this (from next_after_id)."`
}

type adjustedIn struct {
	CodNeg string `json:"codneg" jsonschema:"Ticker, e.g. MGLU3."`
	TpMerc string `json:"tpmerc,omitempty" jsonschema:"Market type filter."`
	CodBDI string `json:"codbdi,omitempty" jsonschema:"BDI filter; use when the ticker has more than one series."`
	From   string `json:"from,omitempty" jsonschema:"First date, inclusive, YYYY-MM-DD."`
	To     string `json:"to,omitempty" jsonschema:"Last date, inclusive, YYYY-MM-DD."`
	Mode   string `json:"mode,omitempty" jsonschema:"'all' (default: share-count events and cash distributions) or 'stock' (share-count events only)."`
	Strict bool   `json:"strict,omitempty" jsonschema:"Fail instead of returning rows that cannot be adjusted."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Rows per page (default 500, max 5000)."`
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous page's next_cursor."`
}

type indicatorsIn struct {
	CodNeg    string `json:"codneg" jsonschema:"Ticker, e.g. PETR4."`
	TpMerc    string `json:"tpmerc,omitempty" jsonschema:"Market type filter."`
	CodBDI    string `json:"codbdi,omitempty" jsonschema:"BDI filter; required when the ticker has more than one series."`
	From      string `json:"from,omitempty" jsonschema:"First date, inclusive, YYYY-MM-DD."`
	To        string `json:"to,omitempty" jsonschema:"Last date, inclusive, YYYY-MM-DD."`
	Source    string `json:"source,omitempty" jsonschema:"'adjusted' (default) or 'raw'."`
	Mode      string `json:"mode,omitempty" jsonschema:"Adjustment mode when source is adjusted: 'all' (default) or 'stock'."`
	Rolling   bool   `json:"rolling,omitempty" jsonschema:"Include per-day rows with SMA/EMA, rolling volatility and drawdown (can be large)."`
	Windows   []int  `json:"windows,omitempty" jsonschema:"Moving-average windows in observations (default 21, 50, 200)."`
	VolWindow int    `json:"vol_window,omitempty" jsonschema:"Rolling volatility window in observations (default 21)."`
}

type signalsIn struct {
	CodNeg string `json:"codneg" jsonschema:"Ticker, e.g. PETR4."`
	TpMerc string `json:"tpmerc,omitempty" jsonschema:"Market type filter."`
	CodBDI string `json:"codbdi,omitempty" jsonschema:"BDI filter; required when the ticker has more than one series."`
	Today  string `json:"today,omitempty" jsonschema:"Reference date for 'days since' and 'upcoming' (YYYY-MM-DD; default today)."`
}

type screenCriterionIn struct {
	Signal string  `json:"signal" jsonschema:"One scalar signal name, e.g. the ones listed in the tool description."`
	Op     string  `json:"op" jsonschema:"Comparison: >=, <=, >, < or =."`
	Value  float64 `json:"value" jsonschema:"Threshold given by the user or declared by you as an assumption. Ratios are fractions (5% = 0.05)."`
}

type screenIn struct {
	Criteria     []screenCriterionIn `json:"criteria,omitempty" jsonschema:"Criteria joined by AND; each compares one signal with one number. Empty lists the whole universe."`
	OrderBy      string              `json:"order_by,omitempty" jsonschema:"ONE signal to order by; omit for alphabetical order by ticker. Requires 'direction'."`
	Direction    string              `json:"direction,omitempty" jsonschema:"asc or desc; required with 'order_by'."`
	CodBDI       string              `json:"codbdi,omitempty" jsonschema:"BDI of the universe (default 02, round lot; any when 'tickers' is given). 12 = real-estate funds, whose distributions exist only if imported."`
	TpMerc       string              `json:"tpmerc,omitempty" jsonschema:"Market type of the universe (default 010, cash)."`
	Tickers      []string            `json:"tickers,omitempty" jsonschema:"Restrict the universe to these tickers."`
	MaxStaleDays *int                `json:"max_stale_days,omitempty" jsonschema:"Drop instruments whose last observation is more than this many weekdays before the last trading day of the base (default 5)."`
	Limit        int                 `json:"limit,omitempty" jsonschema:"Rows per page (default 25, max 100)."`
	Cursor       string              `json:"cursor,omitempty" jsonschema:"next_cursor of the previous page, with the same arguments."`
	Today        string              `json:"today,omitempty" jsonschema:"Reference date for 'days since' (YYYY-MM-DD; default today)."`
}

type compareIn struct {
	CodNeg    string `json:"codneg" jsonschema:"Asset ticker, e.g. PETR4."`
	TpMerc    string `json:"tpmerc,omitempty" jsonschema:"Market type filter for the asset."`
	CodBDI    string `json:"codbdi,omitempty" jsonschema:"BDI filter for the asset; required when the ticker has more than one series."`
	Benchmark string `json:"benchmark,omitempty" jsonschema:"CDI, SELIC, or a ticker in the base used as index proxy: BOVA11 (default, ≈ Ibovespa), SMAL11, IVVB11."`
	From      string `json:"from,omitempty" jsonschema:"First date, inclusive, YYYY-MM-DD."`
	To        string `json:"to,omitempty" jsonschema:"Last date, inclusive, YYYY-MM-DD."`
	Source    string `json:"source,omitempty" jsonschema:"Asset leg: 'adjusted' (default) or 'raw'."`
}

type realIn struct {
	CodNeg string `json:"codneg" jsonschema:"Ticker, e.g. PETR4."`
	TpMerc string `json:"tpmerc,omitempty" jsonschema:"Market type filter."`
	CodBDI string `json:"codbdi,omitempty" jsonschema:"BDI filter; required when the ticker has more than one series."`
	From   string `json:"from,omitempty" jsonschema:"First date, inclusive, YYYY-MM-DD."`
	To     string `json:"to,omitempty" jsonschema:"Last date, inclusive, YYYY-MM-DD."`
	Source string `json:"source,omitempty" jsonschema:"Nominal leg: 'adjusted' (default) or 'raw'."`
}

type pfPositionsIn struct {
	Portfolio string `json:"portfolio,omitempty" jsonschema:"Portfolio name; empty = principal."`
	At        string `json:"at,omitempty" jsonschema:"Reference date, YYYY-MM-DD; empty = last observation in the base."`
}

type pfPerformanceIn struct {
	Portfolio string `json:"portfolio,omitempty" jsonschema:"Portfolio name; empty = principal."`
	From      string `json:"from,omitempty" jsonschema:"First date, inclusive, YYYY-MM-DD; empty = first movement."`
	To        string `json:"to,omitempty" jsonschema:"Last date, inclusive, YYYY-MM-DD; empty = last observation in the base."`
	Benchmark string `json:"benchmark,omitempty" jsonschema:"CDI, SELIC or a ticker of the base used as index proxy (BOVA11 ≈ Ibovespa); empty = no comparison."`
	Real      bool   `json:"real,omitempty" jsonschema:"Also deflate the TWR by the IPCA (whole months)."`
	Rolling   bool   `json:"rolling,omitempty" jsonschema:"Include the daily valuation rows (value, flow, return, index, drawdown)."`
	CashMode  string `json:"cash_mode,omitempty" jsonschema:"'implicit' (default) or 'none'."`
}

type pfIncomeIn struct {
	Portfolio string `json:"portfolio,omitempty" jsonschema:"Portfolio name; empty = principal."`
	From      string `json:"from,omitempty" jsonschema:"Credit date >= YYYY-MM-DD."`
	To        string `json:"to,omitempty" jsonschema:"Credit date <= YYYY-MM-DD; empty = last observation in the base."`
	By        string `json:"by,omitempty" jsonschema:"Grouping: month, type or isin; empty = items only."`
}

type pfSalesIn struct {
	Portfolio string `json:"portfolio,omitempty" jsonschema:"Portfolio name; empty = principal."`
	Year      int    `json:"year,omitempty" jsonschema:"Calendar year; alternative to from/to."`
	From      string `json:"from,omitempty" jsonschema:"Trade date >= YYYY-MM-DD."`
	To        string `json:"to,omitempty" jsonschema:"Trade date <= YYYY-MM-DD; empty = last observation in the base."`
}

type pfStatementIn struct {
	Portfolio string `json:"portfolio,omitempty" jsonschema:"Portfolio name; empty = principal."`
	From      string `json:"from,omitempty" jsonschema:"First date, inclusive, YYYY-MM-DD."`
	To        string `json:"to,omitempty" jsonschema:"Last date, inclusive, YYYY-MM-DD; empty = last observation in the base."`
}

// coverageOut extends quote coverage with the events, rates and portfolio blocks.
type coverageOut struct {
	query.CoverageResult
	Events    *events.Coverage            `json:"events,omitempty"`
	Rates     []benchmarks.SeriesCoverage `json:"reference_series,omitempty"`
	Portfolio *portfolio.BookSummary      `json:"portfolio,omitempty"` // counts only; absent with --no-portfolio
}

// --- plumbing --------------------------------------------------------------

func optDate(s, name string) (civil.Date, error) {
	if strings.TrimSpace(s) == "" {
		return civil.Date{}, nil
	}
	d, err := civil.Parse(s)
	if err != nil {
		return civil.Date{}, fmt.Errorf("%s: %w", name, err)
	}
	return d, nil
}

// outputSchemaOptions teach the schema generator that our value types
// serialise as strings.
var outputSchemaOptions = &jsonschema.ForOptions{
	TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[civil.Date]():      {Types: []string{"string", "null"}, Description: "YYYY-MM-DD; null when unset"},
		reflect.TypeFor[dec.Cents]():       {Type: "string", Description: "Exact decimal with two places, as a string, e.g. \"41.30\"."},
		reflect.TypeFor[json.RawMessage](): {Type: "object"},
	},
}

// addTool registers a typed tool whose structured output is also rendered as
// JSON text content, for clients that ignore structuredContent.
func addTool[In any, Out any](s *mcp.Server, t *mcp.Tool, h func(context.Context, *mcp.CallToolRequest, In) (*mcp.CallToolResult, Out, error)) {
	schema, err := jsonschema.For[Out](outputSchemaOptions)
	if err != nil {
		panic(fmt.Sprintf("mcpserver: output schema for %s: %v", t.Name, err))
	}
	t.OutputSchema = schema
	mcp.AddTool(s, t, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		res, out, err := h(ctx, req, in)
		if err != nil {
			// A plain error becomes a tool result with IsError=true (the SDK
			// does the wrapping), so the model sees the message instead of a
			// protocol failure.
			return nil, out, err
		}
		if res == nil {
			b, _ := json.Marshal(out)
			res = &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}
		}
		return res, out, nil
	})
}
