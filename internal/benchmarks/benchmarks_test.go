package benchmarks_test

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

type env struct {
	ctx context.Context
	db  *store.DB
	bm  *benchmarks.Service
	dir string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	qs, ev := query.New(db), events.New(db)
	return &env{ctx: context.Background(), db: db, bm: benchmarks.New(db, qs, ev), dir: dir}
}

// weekdays returns n weekdays from 2024-01-02.
func weekdays(n int) []civil.Date {
	var out []civil.Date
	for d := civil.Of(2024, 1, 2); len(out) < n; d = d.AddDays(1) {
		if !d.IsWeekend() {
			out = append(out, d)
		}
	}
	return out
}

func (e *env) seed(t *testing.T, series map[string][]dec.Cents) {
	t.Helper()
	var qs []cotahist.Quote
	for ticker, closes := range series {
		for i, d := range weekdays(len(closes)) {
			q := cotahisttest.Cash(ticker, d, closes[i])
			q.PreAbe = closes[i]
			if ticker == "BOVA11" {
				q.CodBDI, q.Especi = "14", "CI"
			}
			qs = append(qs, q)
		}
	}
	p := filepath.Join(e.dir, "q.txt")
	os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644)
	if _, err := ingest.New(e.db).ImportFile(e.ctx, p); err != nil {
		t.Fatal(err)
	}
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestImportRatesAndIndex(t *testing.T) {
	e := newEnv(t)
	days := weekdays(4)
	pts := []benchmarks.RatePoint{{days[0], "0.05"}, {days[1], "0.05"}, {days[2], "0.1"}, {days[3], "0.050788"}}
	raw := []byte(`[payload v1]`)
	r, err := e.bm.ImportRates(e.ctx, "cdi", pts, raw, "sgs12.json")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "completed" || r.Added != 4 || r.Revision != 1 || r.Series != "CDI" || r.First != days[0] || r.Last != days[3] {
		t.Fatalf("import: %+v", *r)
	}
	// Same payload: noop. Different payload, same values + one conflict + one new.
	if r2, _ := e.bm.ImportRates(e.ctx, "CDI", pts, raw, "sgs12.json"); r2.Status != "noop" {
		t.Errorf("noop: %+v", *r2)
	}
	more := append(pts[:3:3], benchmarks.RatePoint{days[3], "0.999"}, benchmarks.RatePoint{weekdays(5)[4], "0.05"})
	r3, err := e.bm.ImportRates(e.ctx, "CDI", more, []byte(`[payload v2]`), "sgs12.json")
	if err != nil {
		t.Fatal(err)
	}
	if r3.Added != 1 || r3.Unchanged != 3 || r3.Conflicts != 1 || r3.Revision != 2 {
		t.Errorf("incremental: %+v", *r3)
	}
	cov, _ := e.bm.Coverage(e.ctx)
	if len(cov) != 1 || cov[0].Points != 5 || cov[0].Series != "CDI" {
		t.Errorf("coverage: %+v", cov)
	}
	if last, _ := e.bm.LastDate(e.ctx, "CDI"); last != weekdays(5)[4] {
		t.Errorf("last date %s", last)
	}
	// Index: 1.0005 · 1.0005 · 1.001 · 1.00050788 · 1.0005; the conflicting
	// value (0.999) was NOT applied.
	idx, err := e.bm.RateIndex(e.ctx, "CDI", civil.Date{}, civil.Date{})
	if err != nil {
		t.Fatal(err)
	}
	want := 1.0005 * 1.0005 * 1.001 * 1.00050788 * 1.0005
	if len(idx) != 5 || !near(idx[4].Close, want, 1e-12) || !near(idx[0].Close, 1.0005, 1e-12) {
		t.Errorf("index: %+v", idx)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, "originals", "bcb")); len(entries) != 2 {
		t.Errorf("originals preserved: %d", len(entries))
	}
	if _, err := e.bm.ImportRates(e.ctx, "CDI", []benchmarks.RatePoint{{days[0], "0.123456789"}}, []byte("x"), "s"); err == nil {
		t.Error("9 decimals accepted")
	}
}

func TestCompareWithTickerAndCDI(t *testing.T) {
	e := newEnv(t)
	// Asset moves 2× the benchmark each day (up to cent rounding):
	// bench 100 → 102 → 101 → 104 → 103; asset 100 → 104 → 101.96 → 108.02 → 105.94.
	e.seed(t, map[string][]dec.Cents{
		"PETR4":  {10000, 10400, 10196, 10802, 10594},
		"BOVA11": {10000, 10200, 10100, 10400, 10300},
	})
	days := weekdays(5)
	var pts []benchmarks.RatePoint
	for _, d := range days {
		pts = append(pts, benchmarks.RatePoint{d, "0.05"})
	}
	if _, err := e.bm.ImportRates(e.ctx, "CDI", pts, []byte("cdi"), "s"); err != nil {
		t.Fatal(err)
	}

	c, err := e.bm.Compare(e.ctx, benchmarks.CompareParams{CodNeg: "PETR4", Benchmark: "bova11"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Observations != 5 || c.Asset.Source != "adjusted" || c.Benchmark.Kind != "instrument" || c.Benchmark.Describes == "" {
		t.Fatalf("legs: %+v", *c)
	}
	if !near(c.Asset.Summary.TotalReturn, 0.0594, 1e-12) || !near(c.Benchmark.Summary.TotalReturn, 0.03, 1e-12) || !near(c.ExcessReturn, 0.0294, 1e-12) {
		t.Errorf("returns: %+v", *c)
	}
	if !near(c.RelativeReturn, 1.0594/1.03-1, 1e-12) {
		t.Errorf("relative %f", c.RelativeReturn)
	}
	if c.Correlation < 0.999 || c.Beta < 1.95 || c.Beta > 2.05 {
		t.Errorf("beta %f corr %f", c.Beta, c.Correlation)
	}

	cdi, err := e.bm.Compare(e.ctx, benchmarks.CompareParams{CodNeg: "PETR4", Benchmark: "CDI"})
	if err != nil {
		t.Fatal(err)
	}
	// CDI index over 5 aligned dates: from idx(day0) to idx(day4) = 1.0005^4 − 1.
	if cdi.Benchmark.Kind != "rate_index" || !near(cdi.Benchmark.Summary.TotalReturn, math.Pow(1.0005, 4)-1, 1e-12) || cdi.Observations != 5 {
		t.Errorf("cdi leg: %+v", cdi.Benchmark)
	}
	if cdi.Correlation != 0 { // constant rate → zero variance → no correlation
		t.Errorf("corr vs constant rate = %f", cdi.Correlation)
	}

	// Errors.
	if _, err := e.bm.Compare(e.ctx, benchmarks.CompareParams{CodNeg: "PETR4", Benchmark: "NOPE3"}); err == nil {
		t.Error("unknown benchmark accepted")
	}
	if _, err := e.bm.Compare(e.ctx, benchmarks.CompareParams{CodNeg: "PETR4", Benchmark: "SELIC"}); err == nil {
		t.Error("missing rate series accepted")
	}
	if _, err := e.bm.Compare(e.ctx, benchmarks.CompareParams{CodNeg: "PETR4", Benchmark: "BOVA11", From: civil.Of(2024, 1, 8)}); !errors.Is(err, benchmarks.ErrNoOverlap) {
		t.Errorf("overlap: %v", err)
	}
}
