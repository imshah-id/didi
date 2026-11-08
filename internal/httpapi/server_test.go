package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
	srv := httptest.NewServer(httpapi.New(qsvc, ev, benchmarks.New(db, qsvc, ev), "test").Handler())
	t.Cleanup(srv.Close)
	return srv, ev
}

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

func TestLoopbackGuard(t *testing.T) {
	s := httpapi.New(nil, nil, nil, "test")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.ListenAndServe(ctx, "0.0.0.0:0", false); err != httpapi.ErrNotLoopback {
		t.Errorf("remote without flag: %v", err)
	}
	if err := s.ListenAndServe(ctx, "127.0.0.1:0", false); err != nil {
		t.Errorf("loopback with cancelled ctx: %v", err)
	}
}
