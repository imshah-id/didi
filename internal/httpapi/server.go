// Package httpapi exposes the read side of Didi as a local JSON API (PRD-F7
// RF-23): the same operations as the MCP tools, for consumers in another
// process or language. Loopback only by default, no authentication, no
// writes.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/phbpx/didi/internal/analytics"
	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/csvout"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/screen"
	"github.com/phbpx/didi/internal/signals"
	"github.com/phbpx/didi/internal/types/civil"
)

// DefaultAddr is where `didi serve` listens.
const DefaultAddr = "127.0.0.1:8777"

// Server holds the services.
type Server struct {
	qs      *query.Service
	ev      *events.Service
	an      *analytics.Service
	sg      *signals.Service
	sc      *screen.Service
	bm      *benchmarks.Service
	pf      *portfolio.Service // nil hides the portfolio routes
	version string
}

// New builds the handler set. pf may be nil to leave the portfolio out
// (ADR-0002 D4: the API is loopback-only by default and carries personal data).
func New(qs *query.Service, ev *events.Service, bm *benchmarks.Service, pf *portfolio.Service, version string) *Server {
	sg := signals.New(qs, ev)
	return &Server{qs: qs, ev: ev, an: analytics.New(qs, ev), sg: sg, sc: screen.New(qs, sg), bm: bm, pf: pf, version: version}
}

// ErrNotLoopback is returned by Listen for non-local addresses without allowRemote.
var ErrNotLoopback = errors.New("httpapi: address is not loopback; pass --allow-remote to expose the API beyond this machine")

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1", s.index)
	mux.HandleFunc("GET /v1/status", s.wrap(s.status))
	mux.HandleFunc("GET /v1/instruments", s.wrap(s.instruments))
	mux.HandleFunc("GET /v1/history", s.wrap(s.history))
	mux.HandleFunc("GET /v1/adjusted", s.wrap(s.adjusted))
	mux.HandleFunc("GET /v1/latest", s.wrap(s.latest))
	mux.HandleFunc("GET /v1/coverage", s.wrap(s.coverage))
	mux.HandleFunc("GET /v1/events", s.wrap(s.eventsList))
	mux.HandleFunc("GET /v1/imports", s.wrap(s.imports))
	mux.HandleFunc("GET /v1/indicators", s.wrap(s.indicators))
	mux.HandleFunc("GET /v1/signals", s.wrap(s.signals))
	mux.HandleFunc("GET /v1/screen", s.wrap(s.screen))
	mux.HandleFunc("GET /v1/compare", s.wrap(s.compare))
	mux.HandleFunc("GET /v1/rates", s.wrap(s.rates))
	mux.HandleFunc("GET /v1/real", s.wrap(s.real))
	if s.pf != nil {
		mux.HandleFunc("GET /v1/portfolio/positions", s.wrap(s.pfPositions))
		mux.HandleFunc("GET /v1/portfolio/performance", s.wrap(s.pfPerformance))
		mux.HandleFunc("GET /v1/portfolio/income", s.wrap(s.pfIncome))
		mux.HandleFunc("GET /v1/portfolio/statement", s.wrap(s.pfStatement))
		mux.HandleFunc("GET /v1/portfolio/sales", s.wrap(s.pfSales))
		mux.HandleFunc("GET /v1/portfolio/classes", s.wrap(s.pfClasses))
		mux.HandleFunc("GET /v1/portfolio/movements", s.wrap(s.pfMovements))
		mux.HandleFunc("GET /v1/portfolios", s.wrap(s.pfList))
	}
	return mux
}

// ListenAndServe serves until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context, addr string, allowRemote bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("httpapi: bad address %q: %w", addr, err)
	}
	if !allowRemote {
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return ErrNotLoopback
		}
	}
	srv := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

type handler func(ctx context.Context, q queryParams) (any, int64, error)

// wrap handles JSON encoding, the revision header and error mapping.
func (s *Server) wrap(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, rev, err := h(r.Context(), queryParams{r.URL.Query()})
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Didi-Version", s.version)
		if rev > 0 {
			w.Header().Set("X-Didi-Revision", strconv.FormatInt(rev, 10))
		}
		if err != nil {
			status, code := http.StatusBadRequest, "bad_request"
			switch {
			case errors.Is(err, query.ErrRevisionChanged):
				status, code = http.StatusConflict, "revision_changed"
			case errors.Is(err, query.ErrBadCursor):
				code = "bad_cursor"
			case errors.Is(err, analytics.ErrAmbiguous):
				code = "ambiguous_instrument"
			case errors.Is(err, analytics.ErrNoData):
				status, code = http.StatusNotFound, "no_data"
			case errors.Is(err, events.ErrUnadjustable):
				status, code = http.StatusUnprocessableEntity, "unadjustable"
			case errors.Is(err, portfolio.ErrNotFound):
				status, code = http.StatusNotFound, "unknown_portfolio"
			case errors.Is(err, portfolio.ErrNoMovements), errors.Is(err, benchmarks.ErrNoOverlap), errors.Is(err, benchmarks.ErrNoInflation), errors.Is(err, benchmarks.ErrNoRates):
				status, code = http.StatusNotFound, "no_data"
			case strings.Contains(err.Error(), "not in the base"):
				status, code = http.StatusNotFound, "unknown_instrument"
			}
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(apiError{Error: err.Error(), Code: code})
			return
		}
		if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
			if t, ok := csvTable(out); ok {
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				csvout.Write(w, t, csvout.Options{Locale: r.URL.Query().Get("locale")})
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(apiError{Error: "format=csv is available for history, adjusted, events, latest, signals, screen, portfolio/positions, portfolio/statement, portfolio/income, portfolio/sales, portfolio/classes and portfolio/performance?rolling=true", Code: "bad_request"})
			return
		}
		json.NewEncoder(w).Encode(out)
	}
}

// csvTable maps a handler result to a CSV table when the result is a series.
func csvTable(out any) (csvout.Table, bool) {
	switch v := out.(type) {
	case *query.HistoryPage:
		return csvout.History(v.Items), true
	case *events.AdjustedPage:
		return csvout.Adjusted(v.Items), true
	case *events.ListResult:
		return csvout.Events(v.Events), true
	case *query.LatestResult:
		return csvout.Latest(v.Quotes), true
	case *signals.Result:
		return csvout.Signals(v.Signals), true
	case *screen.Result:
		return csvout.Screen(v), true
	case *portfolio.PositionsResult:
		return csvout.Positions(v.Positions), true
	case *portfolio.StatementResult:
		return csvout.Statement(v.Entries), true
	case *portfolio.IncomeResult:
		return csvout.Income(v.Items), true
	case *portfolio.PerformanceResult:
		if len(v.Rolling) > 0 {
			return csvout.Performance(v.Rolling), true
		}
	case *portfolio.SalesResult:
		return csvout.Sales(v.Items), true
	case *portfolio.ClassesResult:
		return csvout.Classes(v.Classes), true
	}
	return csvout.Table{}, false
}

func (s *Server) index(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	routes := map[string]string{
		"GET /v1/status":      "revision, coverage, freshness",
		"GET /v1/instruments": "text, tpmerc, codbdi, limit, cursor, group_by",
		"GET /v1/history":     "codneg*, tpmerc, codbdi, from, to, limit, cursor — raw daily series",
		"GET /v1/adjusted":    "codneg*, tpmerc, codbdi, from, to, mode=all|stock, strict, limit, cursor — event-adjusted series",
		"GET /v1/latest":      "codnegs* (comma-separated), tpmerc, codbdi",
		"GET /v1/coverage":    "codneg, tpmerc, codbdi, granularity=year|month — quotes and events coverage",
		"GET /v1/events":      "codneg|isin*, from, to, types, statuses, limit, after_id",
		"GET /v1/imports":     "status, limit, before_id",
		"GET /v1/indicators":  "codneg*, tpmerc, codbdi, from, to, source=adjusted|raw, mode, rolling, windows, vol_window",
		"GET /v1/signals":     "codneg*, tpmerc, codbdi, today — dated factual conditions (no advice, ADR-0001)",
		"GET /v1/screen":      "where (repeatable: SIGNAL OP NUMBER, joined by AND), order=SIGNAL:asc|desc, codbdi, tpmerc, tickers, max_stale_days, limit, cursor, today — instruments satisfying the caller's criteria; no built-in lists (ADR-0001 rule 2-A)",
		"GET /v1/compare":     "codneg*, tpmerc, codbdi, benchmark=BOVA11|CDI|SELIC|ticker, from, to, source — asset vs benchmark on common dates",
		"GET /v1/rates":       "coverage of the Banco Central reference series (CDI, SELIC, IPCA)",
		"GET /v1/real":        "codneg*, tpmerc, codbdi, from, to, source — nominal vs IPCA-deflated return over whole months",
	}
	notes := append(append([]string{}, query.Notes...), analytics.Notes...)
	if s.pf != nil {
		routes["GET /v1/portfolios"] = "the user's portfolios (names, movement counts)"
		routes["GET /v1/portfolio/positions"] = "portfolio, at — positions, average cost, valuation, cash, flows (personal data)"
		routes["GET /v1/portfolio/performance"] = "portfolio, from, to, benchmark, real, rolling, cash_mode=implicit|none — TWR, MWR, risk, result components"
		routes["GET /v1/portfolio/income"] = "portfolio, from, to, by=month|type|isin — estimated and recorded distributions"
		routes["GET /v1/portfolio/statement"] = "portfolio, from, to — chronological book with running cash"
		routes["GET /v1/portfolio/movements"] = "portfolio, from, to, all — recorded movements (raw)"
		routes["GET /v1/portfolio/sales"] = "portfolio, year, from, to — sales by month and asset class, cost written off and result (an input, not a tax computation)"
		routes["GET /v1/portfolio/classes"] = "portfolio — asset class of each ISIN in the book, with the rule or override behind it"
		notes = append(notes, portfolio.Notes...)
	}
	json.NewEncoder(w).Encode(map[string]any{
		"service": "didi", "version": s.version, "read_only": true,
		"portfolio": s.pf != nil,
		"routes":    routes,
		"notes":     notes,
	})
}

// --- handlers ---------------------------------------------------------------

// statusOut adds the portfolio block (counts only) to the base status.
type statusOut struct {
	*query.Status
	Portfolio *portfolio.BookSummary `json:"portfolio,omitempty"`
}

func (s *Server) status(ctx context.Context, _ queryParams) (any, int64, error) {
	st, err := s.qs.Status(ctx, civil.Today())
	if err != nil {
		return nil, 0, err
	}
	out := statusOut{Status: st}
	if s.pf != nil {
		if out.Portfolio, err = s.pf.Summary(ctx); err != nil {
			return nil, 0, err
		}
	}
	return out, st.Revision, nil
}

func (s *Server) pfList(ctx context.Context, _ queryParams) (any, int64, error) {
	out, err := s.pf.ListPortfolios(ctx)
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) pfPositions(ctx context.Context, q queryParams) (any, int64, error) {
	p := portfolio.PositionsParams{Portfolio: q.str("portfolio")}
	if a := q.str("at"); a != "" {
		d, err := civil.Parse(a)
		if err != nil {
			return nil, 0, fmt.Errorf("at: %w", err)
		}
		p.At = d
	}
	out, err := s.pf.Positions(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) pfPerformance(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.pf.Performance(ctx, portfolio.PerformanceParams{Portfolio: q.str("portfolio"), From: from, To: to,
		Benchmark: q.str("benchmark"), Real: q.bool("real"), Rolling: q.bool("rolling"), CashMode: q.str("cash_mode")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) pfIncome(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.pf.Income(ctx, portfolio.IncomeParams{Portfolio: q.str("portfolio"), From: from, To: to, By: q.str("by")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) pfStatement(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.pf.Statement(ctx, portfolio.StatementParams{Portfolio: q.str("portfolio"), From: from, To: to})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) pfSales(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.pf.Sales(ctx, portfolio.SalesParams{Portfolio: q.str("portfolio"), Year: q.int("year"), From: from, To: to})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) pfClasses(ctx context.Context, q queryParams) (any, int64, error) {
	out, err := s.pf.Classes(ctx, q.str("portfolio"))
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) pfMovements(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.pf.Movements(ctx, portfolio.MovementsParams{Portfolio: q.str("portfolio"), From: from, To: to, All: q.bool("all")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) instruments(ctx context.Context, q queryParams) (any, int64, error) {
	out, err := s.qs.SearchInstruments(ctx, query.SearchParams{Text: q.str("text"), TpMerc: q.str("tpmerc"), CodBDI: q.str("codbdi"),
		Limit: q.int("limit"), Cursor: q.str("cursor"), GroupBy: q.str("group_by")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) history(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.qs.History(ctx, query.HistoryParams{InstrumentFilter: q.filter(), From: from, To: to, Limit: q.int("limit"), Cursor: q.str("cursor")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) adjusted(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.ev.Adjusted(ctx, s.qs, events.AdjustParams{CodNeg: q.str("codneg"), TpMerc: q.str("tpmerc"), CodBDI: q.str("codbdi"),
		From: from, To: to, Mode: q.str("mode"), Strict: q.bool("strict"), Limit: q.int("limit"), Cursor: q.str("cursor")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) latest(ctx context.Context, q queryParams) (any, int64, error) {
	codnegs := q.list("codnegs")
	if len(codnegs) == 0 {
		return nil, 0, errors.New("codnegs is required")
	}
	out, err := s.qs.Latest(ctx, codnegs, query.InstrumentFilter{TpMerc: q.str("tpmerc"), CodBDI: q.str("codbdi")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

type coverageOut struct {
	query.CoverageResult
	Events *events.Coverage            `json:"events,omitempty"`
	Rates  []benchmarks.SeriesCoverage `json:"reference_series,omitempty"`
}

func (s *Server) coverage(ctx context.Context, q queryParams) (any, int64, error) {
	out, err := s.qs.Coverage(ctx, query.CoverageParams{InstrumentFilter: q.filter(), Granularity: query.Granularity(q.str("granularity"))})
	if err != nil {
		return nil, 0, err
	}
	evc, err := s.ev.EventsCoverage(ctx)
	if err != nil {
		return nil, 0, err
	}
	rates, err := s.bm.Coverage(ctx)
	if err != nil {
		return nil, 0, err
	}
	return coverageOut{CoverageResult: *out, Events: evc, Rates: rates}, out.Revision, nil
}

func (s *Server) eventsList(ctx context.Context, q queryParams) (any, int64, error) {
	if q.str("codneg") == "" && q.str("isin") == "" {
		return nil, 0, errors.New("codneg or isin is required")
	}
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.ev.List(ctx, events.ListParams{CodNeg: q.str("codneg"), ISIN: q.str("isin"), From: from, To: to,
		Types: q.list("types"), Statuses: q.list("statuses"), Limit: q.int("limit"), AfterID: int64(q.int("after_id"))})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) imports(ctx context.Context, q queryParams) (any, int64, error) {
	out, err := s.qs.ListImports(ctx, query.ImportsParams{Status: q.str("status"), Limit: q.int("limit"), BeforeID: int64(q.int("before_id"))})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) indicators(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	p := analytics.Params{CodNeg: q.str("codneg"), TpMerc: q.str("tpmerc"), CodBDI: q.str("codbdi"), From: from, To: to,
		Source: q.str("source"), Mode: q.str("mode"), Rolling: q.bool("rolling"),
		Params: indicators.Params{VolWindow: q.int("vol_window")}}
	for _, w := range q.list("windows") {
		n, err := strconv.Atoi(w)
		if err != nil || n <= 0 {
			return nil, 0, fmt.Errorf("windows: %q is not a positive integer", w)
		}
		p.Windows = append(p.Windows, n)
	}
	out, err := s.an.Compute(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) signals(ctx context.Context, q queryParams) (any, int64, error) {
	p := signals.Params{CodNeg: q.str("codneg"), TpMerc: q.str("tpmerc"), CodBDI: q.str("codbdi")}
	if t := q.str("today"); t != "" {
		d, err := civil.Parse(t)
		if err != nil {
			return nil, 0, fmt.Errorf("today: %w", err)
		}
		p.Today = d
	}
	out, err := s.sg.Compute(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

// screen lists the instruments whose signals satisfy the caller's criteria
// (PRD-F12). "where" repeats; a comma inside it also separates criteria.
func (s *Server) screen(ctx context.Context, q queryParams) (any, int64, error) {
	p := screen.Params{TpMerc: q.str("tpmerc"), CodBDI: q.str("codbdi"), Tickers: q.list("tickers"), Limit: q.int("limit"), Cursor: q.str("cursor")}
	for _, w := range q.list("where") {
		c, err := screen.ParseCriterion(w)
		if err != nil {
			return nil, 0, err
		}
		p.Criteria = append(p.Criteria, c)
	}
	var err error
	if p.Order, err = screen.ParseOrder(q.str("order")); err != nil {
		return nil, 0, err
	}
	if t := q.str("max_stale_days"); t != "" {
		n, err := strconv.Atoi(t)
		if err != nil {
			return nil, 0, fmt.Errorf("max_stale_days: %w", err)
		}
		p.MaxStaleDays = &n
	}
	if t := q.str("today"); t != "" {
		if p.Today, err = civil.Parse(t); err != nil {
			return nil, 0, fmt.Errorf("today: %w", err)
		}
	}
	out, err := s.sc.Compute(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) compare(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.bm.Compare(ctx, benchmarks.CompareParams{CodNeg: q.str("codneg"), TpMerc: q.str("tpmerc"), CodBDI: q.str("codbdi"),
		Benchmark: q.str("benchmark"), From: from, To: to, Source: q.str("source")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

func (s *Server) rates(ctx context.Context, _ queryParams) (any, int64, error) {
	cov, err := s.bm.Coverage(ctx)
	if err != nil {
		return nil, 0, err
	}
	rev, err := s.qs.Revision(ctx)
	if err != nil {
		return nil, 0, err
	}
	return map[string]any{"revision": rev, "reference_series": cov}, rev, nil
}

func (s *Server) real(ctx context.Context, q queryParams) (any, int64, error) {
	from, to, err := q.dates()
	if err != nil {
		return nil, 0, err
	}
	out, err := s.bm.RealReturn(ctx, benchmarks.RealParams{CodNeg: q.str("codneg"), TpMerc: q.str("tpmerc"), CodBDI: q.str("codbdi"),
		From: from, To: to, Source: q.str("source"), Series: q.str("series")})
	if err != nil {
		return nil, 0, err
	}
	return out, out.Revision, nil
}

// --- query parsing --------------------------------------------------------------

type queryParams struct{ v map[string][]string }

func (q queryParams) str(k string) string { return q.first(k) }

func (q queryParams) int(k string) int {
	s := q.first(k)
	if s == "" {
		return 0
	}
	n, _ := strconv.Atoi(s)
	return n
}

func (q queryParams) bool(k string) bool {
	s := strings.ToLower(q.first(k))
	return s == "1" || s == "true" || s == "yes"
}

func (q queryParams) first(k string) string {
	if vs, ok := q.v[k]; ok && len(vs) > 0 {
		return strings.TrimSpace(vs[0])
	}
	return ""
}

func (q queryParams) list(k string) []string {
	var out []string
	for _, v := range q.v[k] {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func (q queryParams) filter() query.InstrumentFilter {
	return query.InstrumentFilter{CodNeg: q.first("codneg"), TpMerc: q.first("tpmerc"), CodBDI: q.first("codbdi")}
}

func (q queryParams) dates() (from, to civil.Date, err error) {
	if s := q.first("from"); s != "" {
		if from, err = civil.Parse(s); err != nil {
			return from, to, fmt.Errorf("from: %w", err)
		}
	}
	if s := q.first("to"); s != "" {
		if to, err = civil.Parse(s); err != nil {
			return from, to, fmt.Errorf("to: %w", err)
		}
	}
	return from, to, nil
}
