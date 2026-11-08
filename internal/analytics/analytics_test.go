package analytics_test

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/analytics"
	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

type env struct {
	ctx context.Context
	db  *store.DB
	ev  *events.Service
	an  *analytics.Service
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
	qs := query.New(db)
	ev := events.New(db)
	return &env{ctx: context.Background(), db: db, ev: ev, an: analytics.New(qs, ev), dir: dir}
}

// seed loads PETR4 weekdays from start with the closes; extra quotes appended.
func (e *env) seed(t *testing.T, start civil.Date, closes []dec.Cents, extra ...cotahist.Quote) {
	t.Helper()
	var qs []cotahist.Quote
	d := start
	for _, c := range closes {
		for d.IsWeekend() {
			d = d.AddDays(1)
		}
		q := cotahisttest.Cash("PETR4", d, c)
		q.PreAbe = c
		qs = append(qs, q)
		d = d.AddDays(1)
	}
	qs = append(qs, extra...)
	p := filepath.Join(e.dir, "q.txt")
	os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644)
	if _, err := ingest.New(e.db).ImportFile(e.ctx, p); err != nil {
		t.Fatal(err)
	}
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestAdjustedIgnoresSplitJump(t *testing.T) {
	e := newEnv(t)
	// 10 days at 40.00 then a 1:10 split: 4.00 for 10 days, ending 4.40.
	var closes []dec.Cents
	for i := 0; i < 10; i++ {
		closes = append(closes, 4000)
	}
	for i := 0; i < 9; i++ {
		closes = append(closes, 400)
	}
	closes = append(closes, 440)
	e.seed(t, civil.Of(2024, 1, 2), closes)
	// Ex date = 11th weekday from 2024-01-02 = 2024-01-16; com = 2024-01-15.
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeSplit, ComDate: civil.Of(2024, 1, 15), FactorNum: 10, FactorDen: 1, Reason: "test"}); err != nil {
		t.Fatal(err)
	}

	raw, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "PETR4", Source: analytics.SourceRaw})
	if err != nil {
		t.Fatal(err)
	}
	if !near(raw.Summary.TotalReturn, 4.40/40-1, 1e-9) || raw.Source != "raw" || raw.EventsUsed != 0 {
		t.Errorf("raw: %+v", raw.Summary)
	}
	adj, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if adj.Source != "adjusted" || adj.Mode != "all" || adj.EventsUsed != 1 || adj.Clipped {
		t.Fatalf("adjusted meta: %+v", *adj)
	}
	// Adjusted: 4.00 → 4.40 = +10%; drawdown 0 (no fall); vol from the single 10% jump.
	if !near(adj.Summary.TotalReturn, 0.10, 1e-9) || adj.Summary.MaxDrawdown != 0 || adj.Summary.Observations != 20 {
		t.Errorf("adjusted: %+v", adj.Summary)
	}
	if adj.Summary.WorstDay != 0 || !near(adj.Summary.BestDay, 0.10, 1e-9) {
		t.Errorf("best/worst %f %f", adj.Summary.BestDay, adj.Summary.WorstDay)
	}
	if adj.Summary.High != 4.4 || adj.Summary.Low != 4.0 {
		t.Errorf("high/low %f %f", adj.Summary.High, adj.Summary.Low)
	}
	if len(adj.Notes) == 0 || adj.Revision != 2 {
		t.Errorf("notes/revision: %d %d", len(adj.Notes), adj.Revision)
	}

	roll, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "PETR4", Rolling: true, Params: indicators.Params{Windows: []int{5}}})
	if err != nil {
		t.Fatal(err)
	}
	sma4, _ := roll.Rolling[4].Average(5)
	sma3, _ := roll.Rolling[3].Average(5)
	if len(roll.Rolling) != 20 || sma4 == nil || *sma4 != 4 || sma3 != nil {
		t.Errorf("rolling: %+v", roll.Rolling[4])
	}
}

func TestWindowClipAmbiguousAndNoData(t *testing.T) {
	e := newEnv(t)
	frac := cotahisttest.Cash("PETR4", civil.Of(2024, 1, 2), 4000)
	frac.CodBDI = "96"
	e.seed(t, civil.Of(2024, 1, 2), []dec.Cents{10000, 10000, 10000, 10000, 10000}, frac)

	if _, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "PETR4"}); !errors.Is(err, analytics.ErrAmbiguous) {
		t.Errorf("ambiguous: %v", err)
	}
	r, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "PETR4", CodBDI: "02", From: civil.Of(2024, 1, 3), To: civil.Of(2024, 1, 4)})
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.Observations != 2 || r.Covered.From != civil.Of(2024, 1, 3) || r.Requested.From != civil.Of(2024, 1, 3) {
		t.Errorf("window: %+v", r.Summary)
	}
	if _, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "PETR4", CodBDI: "02", From: civil.Of(2025, 1, 1)}); !errors.Is(err, analytics.ErrNoData) {
		t.Errorf("no data: %v", err)
	}
	if _, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "NOPE3"}); err == nil {
		t.Error("unknown ticker accepted")
	}
	if _, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "PETR4", CodBDI: "02", Source: "weird"}); err == nil {
		t.Error("bad source accepted")
	}

	// A dividend whose com date has no observation makes the earlier stretch
	// unadjustable: indicators clip to the adjustable part and say so.
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeDividend, ComDate: civil.Of(2024, 1, 6), Value: "1", Reason: "gap"}); err != nil {
		t.Fatal(err)
	}
	c, err := e.an.Compute(e.ctx, analytics.Params{CodNeg: "PETR4", CodBDI: "02"})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Clipped || c.Covered.From != civil.Of(2024, 1, 8) || len(c.Unadjustable) != 1 || c.Summary.Observations != 1 {
		t.Errorf("clip: %+v covered=%+v", c.Clipped, c.Covered)
	}
}
