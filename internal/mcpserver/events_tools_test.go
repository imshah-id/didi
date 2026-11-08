package mcpserver_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

func TestEventsToolsThroughMCP(t *testing.T) {
	cs, im, dir := connect(t)
	d1, d2, d3 := civil.Of(2024, 1, 2), civil.Of(2024, 1, 3), civil.Of(2024, 1, 4)
	loadFile(t, im, dir,
		cotahisttest.Cash("PETR4", d1, 10000),
		cotahisttest.Cash("PETR4", d2, 10000),
		cotahisttest.Cash("PETR4", d3, 10000),
	)
	// The events service needs the same database the server was given;
	// reopen it through the data dir.
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ev := events.New(db)
	if _, err := ev.Add(context.Background(), events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeDividend, ComDate: d2, Value: "2", Reason: "test"}); err != nil {
		t.Fatal(err)
	}

	out := call(t, cs, "get_corporate_events", map[string]any{"codneg": "PETR4"})
	evs := out["events"].([]any)
	if len(evs) != 1 {
		t.Fatalf("events = %v", out)
	}
	e := evs[0].(map[string]any)
	if e["type"] != "dividendo" || e["value"] != "2.00000000000" || e["ex_date"] != "2024-01-04" || e["status"] != "confirmado" {
		t.Errorf("event = %v", e)
	}
	if notes, _ := out["notes"].([]any); len(notes) == 0 {
		t.Error("notes missing")
	}

	out = call(t, cs, "get_adjusted_history", map[string]any{"codneg": "PETR4"})
	items := out["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("items = %d", len(items))
	}
	first, last := items[0].(map[string]any), items[2].(map[string]any)
	if first["factor"] != "0.9800000000" || first["adj_close"] != "98.000000" || first["close"] != "100.00" || first["adjustable"] != true {
		t.Errorf("first row = %v", first)
	}
	if last["factor"] != "1.0000000000" {
		t.Errorf("last row = %v", last)
	}
	if used := out["events_used"].([]any); len(used) != 1 {
		t.Errorf("events_used = %v", used)
	}
	if !strings.Contains(out["method"].(string), "Pcom") {
		t.Errorf("method = %v", out["method"])
	}

	// Coverage carries the events block.
	out = call(t, cs, "get_coverage", map[string]any{})
	evc, ok := out["events"].(map[string]any)
	if !ok || evc["first_com_date"] != "2024-01-03" {
		t.Errorf("coverage events block = %v", out["events"])
	}

	// Unknown ticker: explicit emptiness; bad mode: tool error.
	out = call(t, cs, "get_corporate_events", map[string]any{"codneg": "NOPE3"})
	if len(out["isins"].([]any)) != 0 || len(out["events"].([]any)) != 0 {
		t.Errorf("unknown ticker = %v", out)
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_adjusted_history", Arguments: map[string]any{"codneg": "PETR4", "mode": "weird"}})
	if err != nil || !res.IsError {
		t.Errorf("bad mode: err=%v isError=%v", err, res != nil && res.IsError)
	}

	// Indicators in one call: adjusted by default, flat series → 0 return
	// after the dividend adjustment except the factor step.
	out = call(t, cs, "get_indicators", map[string]any{"codneg": "PETR4", "windows": []int{2}, "rolling": true})
	if out["source"] != "adjusted" || out["events_used"].(float64) != 1 || out["clipped"] != false {
		t.Errorf("indicators meta = %v", out)
	}
	sum := out["summary"].(map[string]any)
	if sum["observations"].(float64) != 3 || sum["first_close"].(float64) != 98 || sum["last_close"].(float64) != 100 {
		t.Errorf("indicators summary = %v", sum)
	}
	if rows := out["rolling"].([]any); len(rows) != 3 || rows[1].(map[string]any)["averages"] == nil {
		t.Errorf("rolling = %v", out["rolling"])
	}
	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_indicators", Arguments: map[string]any{"codneg": "PETR4", "source": "weird"}})
	if err != nil || !res.IsError {
		t.Errorf("bad source: err=%v", err)
	}
}
