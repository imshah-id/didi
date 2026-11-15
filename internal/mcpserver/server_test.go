package mcpserver_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/mcpserver"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

func connect(t *testing.T) (*mcp.ClientSession, *ingest.Importer, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	qs, ev := query.New(db), events.New(db)
	server := mcpserver.New(qs, ev, benchmarks.New(db, qs, ev), portfolio.New(db), "test")
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs, ingest.New(db), dir
}

func loadFile(t *testing.T, im *ingest.Importer, dir string, quotes ...cotahist.Quote) {
	t.Helper()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), quotes), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := im.ImportFile(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("%s: tool error: %s", name, res.Content[0].(*mcp.TextContent).Text)
	}
	out := map[string]any{}
	b, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	// Text content must mirror structured content for clients that ignore it.
	if tc, ok := res.Content[0].(*mcp.TextContent); !ok || !strings.Contains(tc.Text, `"revision"`) {
		t.Errorf("%s: text content missing or not JSON", name)
	}
	return out
}

func TestToolsDiscoverableWithSemantics(t *testing.T) {
	cs, _, _ := connect(t)
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"search_instruments": false, "get_price_history": false, "get_latest_quotes": false, "get_coverage": false, "list_imports": false,
		"get_corporate_events": false, "get_adjusted_history": false, "get_indicators": false, "get_signals": false, "screen_signals": false, "compare_with_benchmark": false, "get_real_return": false,
		"get_portfolio_positions": false, "get_portfolio_performance": false, "get_portfolio_income": false, "get_portfolio_statement": false, "get_portfolio_sales": false}
	for _, tl := range tools.Tools {
		if _, ok := want[tl.Name]; !ok {
			t.Errorf("unexpected tool %s", tl.Name)
		}
		want[tl.Name] = true
		if tl.Annotations == nil || !tl.Annotations.ReadOnlyHint {
			t.Errorf("%s: not marked read-only", tl.Name)
		}
		if tl.OutputSchema == nil {
			t.Errorf("%s: no output schema", tl.Name)
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("tool %s missing", name)
		}
	}
	for _, tl := range tools.Tools {
		if tl.Name == "get_price_history" || tl.Name == "get_latest_quotes" {
			if !strings.Contains(tl.Description, "NOT adjusted") {
				t.Errorf("%s description lacks the unadjusted-price caveat", tl.Name)
			}
		}
		// ADR-0001: the tools an assistant reaches for when asked "should I
		// buy?" carry the no-recommendation framing.
		if tl.Name == "get_indicators" || tl.Name == "get_adjusted_history" {
			if !strings.Contains(tl.Description, "NO RECOMMENDATIONS") {
				t.Errorf("%s description lacks the no-advice caveat (ADR-0001)", tl.Name)
			}
		}
		// PRD-F12 §5: the tools that answer "what did it pay?" say that FII,
		// BDR and ETF distributions come only from the manual CSV import.
		if tl.Name == "get_corporate_events" || tl.Name == "get_adjusted_history" || tl.Name == "get_signals" {
			if !strings.Contains(tl.Description, "import-csv") {
				t.Errorf("%s description lacks the manual-import note (PRD-F12 §5)", tl.Name)
			}
		}
		// ADR-0001 rule 2-A: the screen says whose criteria these are, that the
		// result is not a selection, and offers no threshold of its own.
		if tl.Name == "screen_signals" {
			for _, must := range []string{"NO RECOMMENDATIONS", "GIVEN BY THE CALLER", "NOT a selection", "import-csv", "rule 2-A",
				"REPORTING IS MANDATORY", "'summary'", "could NOT be evaluated", "your own assumption", "acts_with_several_form_versions"} {
				if !strings.Contains(tl.Description, must) {
					t.Errorf("screen_signals description lacks %q", must)
				}
			}
			if regexp.MustCompile(`[a-z_0-9]\s*(>=|<=|>|<|=)\s*\d`).MatchString(tl.Description) {
				t.Error("screen_signals description carries a ready-made criterion (rule 2-A item 3)")
			}
		}
		// ADR-0002 decorrência (b): portfolio tools carry their own caveat.
		if strings.HasPrefix(tl.Name, "get_portfolio_") {
			if !strings.Contains(tl.Description, "PORTFOLIO SEMANTICS") || !strings.Contains(tl.Description, "NO RECOMMENDATIONS") {
				t.Errorf("%s description lacks the portfolio or no-advice caveat (ADR-0002)", tl.Name)
			}
		}
	}
}

func TestNoPortfolioHidesTools(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	qs, ev := query.New(db), events.New(db)
	if _, err := mcpserver.New(qs, ev, benchmarks.New(db, qs, ev), nil, "test").Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if strings.HasPrefix(tl.Name, "get_portfolio_") {
			t.Errorf("tool %s exposed with --no-portfolio", tl.Name)
		}
	}
	if len(tools.Tools) != 12 {
		t.Errorf("tools = %d, want 12", len(tools.Tools))
	}
	out := call(t, cs, "get_coverage", map[string]any{})
	if _, ok := out["portfolio"]; ok {
		t.Error("coverage exposes the portfolio block with --no-portfolio")
	}
}

func TestPortfolioToolsThroughMCP(t *testing.T) {
	cs, im, dir := connect(t)
	d1, d2, d3 := civil.Of(2024, 1, 2), civil.Of(2024, 1, 3), civil.Of(2024, 1, 4)
	loadFile(t, im, dir,
		cotahisttest.Cash("PETR4", d1, 4000),
		cotahisttest.Cash("PETR4", d2, 4100),
		cotahisttest.Cash("PETR4", d3, 4200),
	)
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := portfolio.New(db).Add(context.Background(), portfolio.NewMovement{Type: portfolio.TypeBuy, TradeDate: d1, CodNeg: "PETR4", Quantity: 10, Price: 4000}); err != nil {
		t.Fatal(err)
	}

	out := call(t, cs, "get_coverage", map[string]any{})
	pb, _ := out["portfolio"].(map[string]any)
	if pb == nil || pb["movements"].(float64) != 1 {
		t.Errorf("coverage portfolio block = %v", out["portfolio"])
	}
	out = call(t, cs, "get_portfolio_positions", map[string]any{})
	if pos := out["positions"].([]any); len(pos) != 1 || pos[0].(map[string]any)["market_value"] != "420.00" {
		t.Errorf("positions = %v", out["positions"])
	}
	if flows := out["flows"].([]any); len(flows) != 1 || flows[0].(map[string]any)["implicit"] != true {
		t.Errorf("flows = %v", out["flows"])
	}
	out = call(t, cs, "get_portfolio_performance", map[string]any{"rolling": true})
	if twr := out["twr"].(float64); twr < 0.0499 || twr > 0.0501 {
		t.Errorf("twr = %v", twr)
	}
	if len(out["rolling"].([]any)) != 4 { // base day + 3 measured days
		t.Errorf("rolling = %d", len(out["rolling"].([]any)))
	}
	out = call(t, cs, "get_portfolio_income", map[string]any{"by": "type"})
	if out["total_net"] != "0.00" {
		t.Errorf("income = %v", out)
	}
	out = call(t, cs, "get_portfolio_statement", map[string]any{})
	if len(out["entries"].([]any)) != 2 { // implicit deposit + buy
		t.Errorf("statement = %v", out["entries"])
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_portfolio_positions", Arguments: map[string]any{"portfolio": "nope"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Error("unknown portfolio should be a tool error")
	}
}

func TestScreenThroughMCP(t *testing.T) {
	cs, im, dir := connect(t)
	d1, d2 := civil.Of(2024, 1, 2), civil.Of(2024, 1, 3)
	loadFile(t, im, dir,
		cotahisttest.Cash("PETR4", d1, 4000),
		cotahisttest.Cash("PETR4", d2, 4100),
		cotahisttest.Cash("VALE3", d1, 7000),
		cotahisttest.Cash("VALE3", d2, 7100),
	)
	out := call(t, cs, "screen_signals", map[string]any{
		"criteria": []map[string]any{{"signal": "last_close", "op": ">=", "value": 50}}, "today": "2024-01-04"})
	rows := out["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["codneg"] != "VALE3" || out["matched"].(float64) != 1 || out["ordered_by"] != nil {
		t.Errorf("screen: %v", out)
	}
	// The sentence the assistant is told to repeat comes with the result.
	if s, _ := out["summary"].(string); !strings.Contains(s, "Universe: 2 instrument(s)") || !strings.Contains(s, "1 satisfy the criteria") || !strings.Contains(s, "None was left unevaluated") {
		t.Errorf("summary: %q", out["summary"])
	}
	if u := out["universe"].(map[string]any); u["size"].(float64) != 2 || u["codbdi"] != "02" || u["reference_date"] != "2024-01-03" {
		t.Errorf("universe: %v", u)
	}
	// Ordered by one signal, explicitly.
	out = call(t, cs, "screen_signals", map[string]any{"order_by": "last_close", "direction": "desc", "today": "2024-01-04"})
	if rows := out["rows"].([]any); len(rows) != 2 || rows[0].(map[string]any)["codneg"] != "VALE3" {
		t.Errorf("ordered: %v", out["rows"])
	}
	// Nobody has cash events here: ordering by yield evaluates no one and
	// says why, instead of listing zeros.
	out = call(t, cs, "screen_signals", map[string]any{"order_by": "trailing_yield_12m", "direction": "desc", "today": "2024-01-04"})
	if ne := out["not_evaluated"].([]any); len(out["rows"].([]any)) != 0 || len(ne) != 1 || ne[0].(map[string]any)["count"].(float64) != 2 {
		t.Errorf("not evaluated: %v", out)
	}
	// Rule 2-A violations are tool errors.
	for _, bad := range []map[string]any{
		{"order_by": "last_close"},
		{"order_by": "last_close,return_21d", "direction": "desc"},
		{"criteria": []map[string]any{{"signal": "last_close+return_21d", "op": ">", "value": 1}}},
		{"criteria": []map[string]any{{"signal": "last_close", "op": "!=", "value": 1}}},
		{"criteria": []map[string]any{{"signal": "upcoming_payments", "op": ">", "value": 0}}},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "screen_signals", Arguments: bad})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Errorf("%v should be a tool error", bad)
		}
	}
}

func TestQueriesThroughMCP(t *testing.T) {
	cs, im, dir := connect(t)
	d1, d2 := civil.Of(2024, 1, 2), civil.Of(2024, 1, 3)
	loadFile(t, im, dir,
		cotahisttest.Cash("PETR4", d1, 4000),
		cotahisttest.Cash("PETR4", d2, 4100),
		cotahisttest.Cash("VALE3", d1, 7000),
	)

	out := call(t, cs, "search_instruments", map[string]any{"text": "PETR"})
	if n := len(out["instruments"].([]any)); n != 1 {
		t.Errorf("search = %d", n)
	}

	out = call(t, cs, "get_price_history", map[string]any{"codneg": "PETR4", "from": "2024-01-02", "to": "2024-01-02"})
	items := out["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	row := items[0].(map[string]any)
	if row["close"] != "40.00" || row["trade_date"] != "2024-01-02" || row["currency"] != "R$" {
		t.Errorf("row = %v", row)
	}
	if notes, _ := out["notes"].([]any); len(notes) == 0 {
		t.Error("notes missing from history response")
	}

	// Pagination: limit 1 yields a cursor, second page completes the series.
	out = call(t, cs, "get_price_history", map[string]any{"codneg": "PETR4", "limit": 1})
	cur, _ := out["next_cursor"].(string)
	if cur == "" {
		t.Fatal("expected cursor")
	}
	out = call(t, cs, "get_price_history", map[string]any{"codneg": "PETR4", "limit": 1, "cursor": cur})
	if len(out["items"].([]any)) != 1 || out["next_cursor"] != nil {
		t.Errorf("page 2 = %v", out)
	}

	// Unknown ticker: explicit absence, not an error.
	out = call(t, cs, "get_price_history", map[string]any{"codneg": "NOPE3"})
	if len(out["instruments"].([]any)) != 0 || len(out["items"].([]any)) != 0 {
		t.Errorf("unknown ticker = %v", out)
	}

	out = call(t, cs, "get_latest_quotes", map[string]any{"codnegs": []string{"PETR4", "NOPE3"}})
	if len(out["quotes"].([]any)) != 1 || len(out["not_found"].([]any)) != 1 {
		t.Errorf("latest = %v", out)
	}

	out = call(t, cs, "get_coverage", map[string]any{"codneg": "PETR4", "granularity": "month"})
	if out["observations"].(float64) != 2 {
		t.Errorf("coverage = %v", out)
	}

	out = call(t, cs, "list_imports", map[string]any{})
	if len(out["imports"].([]any)) != 1 {
		t.Errorf("imports = %v", out)
	}
}

func TestDomainErrorsAreToolErrors(t *testing.T) {
	cs, _, _ := connect(t)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "get_price_history", Arguments: map[string]any{"codneg": "PETR4", "from": "2024-02-01", "to": "2024-01-01"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatal("inverted range should be a tool error")
	}
	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "get_price_history", Arguments: map[string]any{"codneg": "PETR4", "cursor": "zzz"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatal("bad cursor should be a tool error")
	}
}
