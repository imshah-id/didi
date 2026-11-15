package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/httpapi"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

func setup(t *testing.T) (*httptest.Server, *events.Service) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var qs []cotahist.Quote
	d := civil.Of(2024, 1, 2)
	for i := 0; i < 5; i++ {
		for d.IsWeekend() {
			d = d.AddDays(1)
		}
		q := cotahisttest.Cash("PETR4", d, dec.Cents(10000+100*i))
		q.PreAbe = q.PreUlt
		qs = append(qs, q)
		d = d.AddDays(1)
	}
	p := filepath.Join(dir, "q.txt")
	os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644)
	if _, err := ingest.New(db).ImportFile(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	qsvc, ev := query.New(db), events.New(db)
	srv := httptest.NewServer(httpapi.New(qsvc, ev, benchmarks.New(db, qsvc, ev), portfolio.New(db), "test").Handler())
	t.Cleanup(srv.Close)
	testDB = db
	return srv, ev
}

var testDB *store.DB

func get(t *testing.T, srv *httptest.Server, path string) (int, http.Header, map[string]any) {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("%s: decode: %v", path, err)
	}
	return resp.StatusCode, resp.Header, out
}

func TestRoutes(t *testing.T) {
	srv, ev := setup(t)
	if _, err := ev.Add(context.Background(), events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeDividend, ComDate: civil.Of(2024, 1, 3), Value: "2", Reason: "t"}); err != nil {
		t.Fatal(err)
	}

	code, hdr, out := get(t, srv, "/v1/status")
	if code != 200 || hdr.Get("X-Didi-Revision") != "2" || out["observations"].(float64) != 5 {
		t.Errorf("status: %d %v %v", code, hdr.Get("X-Didi-Revision"), out)
	}
	code, _, out = get(t, srv, "/v1")
	if code != 200 || out["read_only"] != true {
		t.Errorf("index: %d %v", code, out)
	}
	_, _, out = get(t, srv, "/v1/instruments?text=PETR")
	if len(out["instruments"].([]any)) != 1 {
		t.Errorf("instruments: %v", out)
	}
	_, _, out = get(t, srv, "/v1/history?codneg=PETR4&from=2024-01-03&to=2024-01-04")
	if len(out["items"].([]any)) != 2 {
		t.Errorf("history: %v", out)
	}
	_, _, out = get(t, srv, "/v1/adjusted?codneg=PETR4&limit=2")
	if len(out["items"].([]any)) != 2 || out["next_cursor"] == nil || len(out["events_used"].([]any)) != 1 {
		t.Errorf("adjusted: %v", out)
	}
	_, _, out = get(t, srv, "/v1/latest?codnegs=PETR4,NOPE3")
	if len(out["quotes"].([]any)) != 1 || len(out["not_found"].([]any)) != 1 {
		t.Errorf("latest: %v", out)
	}
	_, _, out = get(t, srv, "/v1/coverage")
	if out["events"] == nil || out["observations"].(float64) != 5 {
		t.Errorf("coverage: %v", out)
	}
	_, _, out = get(t, srv, "/v1/events?codneg=PETR4")
	if len(out["events"].([]any)) != 1 {
		t.Errorf("events: %v", out)
	}
	_, _, out = get(t, srv, "/v1/imports")
	if len(out["imports"].([]any)) != 1 {
		t.Errorf("imports: %v", out)
	}
	code, _, out = get(t, srv, "/v1/indicators?codneg=PETR4&windows=2&rolling=true")
	if code != 200 || out["source"] != "adjusted" || out["events_used"].(float64) != 1 || len(out["rolling"].([]any)) != 5 {
		t.Errorf("indicators: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/signals?codneg=PETR4&today=2024-01-10")
	if code != 200 || len(out["signals"].([]any)) == 0 || len(out["unavailable"].([]any)) == 0 {
		t.Errorf("signals: %d %v", code, out)
	}

	// Screen: the caller's criteria over the signals (PRD-F12).
	code, _, out = get(t, srv, "/v1/screen?today=2024-01-10&where="+url.QueryEscape("trailing_yield_12m>0")+"&where="+url.QueryEscape("last_close>=1")+"&order=trailing_yield_12m:desc")
	if code != 200 || out["matched"].(float64) != 1 || len(out["rows"].([]any)) != 1 || out["ordered_by"].(map[string]any)["direction"] != "desc" || len(out["criteria"].([]any)) != 2 {
		t.Errorf("screen: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/screen?order=last_close,return_21d:desc")
	if code != 400 || !strings.Contains(out["error"].(string), "rule 2-A") {
		t.Errorf("screen with two order signals: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/screen?where="+url.QueryEscape("last_distribution>1"))
	if code != 400 {
		t.Errorf("screen on a structured signal: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1")
	if _, ok := out["routes"].(map[string]any)["GET /v1/screen"]; code != 200 || !ok {
		t.Errorf("index lacks the screen route: %v", out["routes"])
	}

	// CSV dialects on series routes.
	resp, err := http.Get(srv.URL + "/v1/adjusted?codneg=PETR4&format=csv")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/csv; charset=utf-8" || !strings.HasPrefix(string(body), "date,codneg,codbdi,") || strings.Count(string(body), "\n") != 6 {
		t.Errorf("csv: %s %q", resp.Header.Get("Content-Type"), body)
	}
	resp, _ = http.Get(srv.URL + "/v1/history?codneg=PETR4&format=csv&locale=br&limit=1")
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), ";100,00;") || !strings.Contains(string(body), "\r\n") {
		t.Errorf("csv br: %q", body)
	}
	if code, _, out = get(t, srv, "/v1/indicators?codneg=PETR4&format=csv"); code != 400 {
		t.Errorf("csv on a non-series route: %d %v", code, out)
	}

	// Errors.
	code, _, out = get(t, srv, "/v1/history")
	if code != 400 || out["code"] != "bad_request" {
		t.Errorf("missing codneg: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/indicators?codneg=NOPE3")
	if code != 404 || out["code"] != "unknown_instrument" {
		t.Errorf("unknown: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/history?codneg=PETR4&cursor=zzz")
	if code != 400 || out["code"] != "bad_cursor" {
		t.Errorf("bad cursor: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/history?codneg=PETR4&from=2024-13-01")
	if code != 400 {
		t.Errorf("bad date: %d %v", code, out)
	}
	code, _, _ = get(t, srv, "/v1/events")
	if code != 400 {
		t.Errorf("events without filter: %d", code)
	}
}

func TestPortfolioRoutes(t *testing.T) {
	srv, _ := setup(t)
	ctx := context.Background()
	pf := portfolio.New(testDB)
	// Two buys at the close on the first two days (100.00, 101.00), no fees.
	if _, err := pf.Add(ctx, portfolio.NewMovement{Type: portfolio.TypeBuy, TradeDate: civil.Of(2024, 1, 2), CodNeg: "PETR4", Quantity: 10, Price: 10000}); err != nil {
		t.Fatal(err)
	}
	if _, err := pf.Add(ctx, portfolio.NewMovement{Type: portfolio.TypeBuy, TradeDate: civil.Of(2024, 1, 3), CodNeg: "PETR4", Quantity: 10, Price: 10100}); err != nil {
		t.Fatal(err)
	}

	code, _, out := get(t, srv, "/v1/status")
	if code != 200 || out["portfolio"].(map[string]any)["movements"].(float64) != 2 {
		t.Errorf("status portfolio block: %d %v", code, out["portfolio"])
	}
	code, _, out = get(t, srv, "/v1")
	if code != 200 || out["portfolio"] != true {
		t.Errorf("index: %d %v", code, out["portfolio"])
	}
	code, _, out = get(t, srv, "/v1/portfolios")
	if code != 200 || len(out["portfolios"].([]any)) != 1 {
		t.Errorf("portfolios: %d %v", code, out)
	}
	code, hdr, out := get(t, srv, "/v1/portfolio/positions")
	if code != 200 || hdr.Get("X-Didi-Revision") == "" || out["total_market_value"] != "2080.00" || out["implicit_deposits"] != "2010.00" {
		t.Errorf("positions: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/portfolio/performance?rolling=true&cash_mode=none")
	// Day 1: 10 @ 100 → 1000 (flow 1000, V 1000, r 0). Day 2: +10 @ 101 (flow 1010), V 20×101 = 2020 → r 0.498%.
	// Days 3-5: 102, 103, 104. Index = 1 × 2020/2010 × 2040/2020 × 2060/2040 × 2080/2060 = 2080/2010.
	if code != 200 || out["cash_mode"] != "none" || out["end_value"] != "2080.00" || out["net_flows"] != "2010.00" {
		t.Errorf("performance: %d %v", code, out)
	}
	if twr := out["twr"].(float64); twr < 2080.0/2010-1-1e-9 || twr > 2080.0/2010-1+1e-9 {
		t.Errorf("twr = %v", twr)
	}
	code, _, out = get(t, srv, "/v1/portfolio/income?by=month")
	if code != 200 || out["total_net"] != "0.00" {
		t.Errorf("income: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/portfolio/statement")
	if code != 200 || len(out["entries"].([]any)) != 4 {
		t.Errorf("statement: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/portfolio/movements")
	if code != 200 || len(out["movements"].([]any)) != 2 {
		t.Errorf("movements: %d %v", code, out)
	}
	// Sell 5 @ 104 on the last day: cost out 5 × 100.50 = 502.50, result 17.50.
	if _, err := pf.Add(ctx, portfolio.NewMovement{Type: portfolio.TypeSell, TradeDate: civil.Of(2024, 1, 8), CodNeg: "PETR4", Quantity: 5, Price: 10400}); err != nil {
		t.Fatal(err)
	}
	code, _, out = get(t, srv, "/v1/portfolio/sales?year=2024")
	if code != 200 || out["total_result"] != "17.50" || len(out["months"].([]any)) != 1 {
		t.Errorf("sales: %d %v", code, out)
	}
	if items := out["items"].([]any); len(items) != 1 || items[0].(map[string]any)["class"] != "acao" {
		t.Errorf("sales items: %v", out["items"])
	}
	code, _, out = get(t, srv, "/v1/portfolio/classes")
	if code != 200 || len(out["classes"].([]any)) != 1 {
		t.Errorf("classes: %d %v", code, out)
	}
	resp0, err := http.Get(srv.URL + "/v1/portfolio/sales?year=2024&format=csv")
	if err != nil {
		t.Fatal(err)
	}
	body0, _ := io.ReadAll(resp0.Body)
	resp0.Body.Close()
	if !strings.HasPrefix(string(body0), "date,isin,codneg,class,") || strings.Count(string(body0), "\n") != 2 {
		t.Errorf("sales csv: %q", body0)
	}
	resp, err := http.Get(srv.URL + "/v1/portfolio/positions?format=csv")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(string(body), "isin,codneg,quantity,") || strings.Count(string(body), "\n") != 2 {
		t.Errorf("positions csv: %q", body)
	}
	code, _, out = get(t, srv, "/v1/portfolio/positions?portfolio=nope")
	if code != 404 || out["code"] != "unknown_portfolio" {
		t.Errorf("unknown portfolio: %d %v", code, out)
	}
	code, _, out = get(t, srv, "/v1/portfolio/performance?benchmark=CDI")
	if code != 404 || out["code"] != "no_data" {
		t.Errorf("benchmark without rates: %d %v", code, out)
	}

	// --no-portfolio: routes absent, blocks absent.
	qsvc, ev := query.New(testDB), events.New(testDB)
	hidden := httptest.NewServer(httpapi.New(qsvc, ev, benchmarks.New(testDB, qsvc, ev), nil, "test").Handler())
	defer hidden.Close()
	if resp, err := http.Get(hidden.URL + "/v1/portfolio/positions"); err != nil || resp.StatusCode != 404 {
		t.Errorf("hidden portfolio route: %v %v", err, resp)
	} else {
		resp.Body.Close()
	}
	code, _, out = get(t, hidden, "/v1/status")
	if code != 200 || out["portfolio"] != nil {
		t.Errorf("hidden status block: %d %v", code, out["portfolio"])
	}
}

func TestLoopbackGuard(t *testing.T) {
	s := httpapi.New(nil, nil, nil, nil, "test")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.ListenAndServe(ctx, "0.0.0.0:0", false); err != httpapi.ErrNotLoopback {
		t.Errorf("remote without flag: %v", err)
	}
	if err := s.ListenAndServe(ctx, "127.0.0.1:0", false); err != nil {
		t.Errorf("loopback with cancelled ctx: %v", err)
	}
}
