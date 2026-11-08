package benchmarks_test

import (
	"errors"
	"math"
	"testing"

	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

func TestRealReturnWholeMonths(t *testing.T) {
	e := newEnv(t)
	// PETR4 at 100.00 on 2024-01-02, rising to 110.00 by the 80th weekday
	// (late April 2024). IPCA published for Jan–Mar 2024 only (1% each).
	closes := make([]dec.Cents, 80)
	for i := range closes {
		closes[i] = dec.Cents(10000 + i*10000/79)
	}
	closes[79] = 11000
	e.seed(t, map[string][]dec.Cents{"PETR4": closes})
	if _, err := e.bm.RealReturn(e.ctx, benchmarks.RealParams{CodNeg: "PETR4"}); !errors.Is(err, benchmarks.ErrNoInflation) {
		t.Fatalf("without IPCA: %v", err)
	}
	ipca := []benchmarks.RatePoint{{civil.Of(2024, 1, 1), "1.00"}, {civil.Of(2024, 2, 1), "1.00"}, {civil.Of(2024, 3, 1), "1.00"}}
	if _, err := e.bm.ImportRates(e.ctx, "IPCA", ipca, []byte("ipca"), "sgs433"); err != nil {
		t.Fatal(err)
	}

	r, err := e.bm.RealReturn(e.ctx, benchmarks.RealParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	// 'to' (late April) is after the last published month (March): clipped
	// to 2024-03-29 (last weekday of March); inflation = Feb + Mar = 2.01%.
	if !r.Clipped || r.To != civil.Of(2024, 3, 29) || r.Inflation.Months != 2 || r.Inflation.FromMonth != civil.Of(2024, 2, 1) || r.Inflation.ToMonth != civil.Of(2024, 3, 1) {
		t.Fatalf("window: %+v infl=%+v", *r, r.Inflation)
	}
	if !near(r.Inflation.Accumulated, 1.01*1.01-1, 1e-12) {
		t.Errorf("accumulated %f", r.Inflation.Accumulated)
	}
	wantReal := (1+r.Nominal.TotalReturn)/(1.01*1.01) - 1
	if !near(r.RealTotalReturn, wantReal, 1e-12) || r.RealTotalReturn >= r.Nominal.TotalReturn {
		t.Errorf("real %f nominal %f", r.RealTotalReturn, r.Nominal.TotalReturn)
	}
	if r.RealCAGR == 0 || math.IsNaN(r.RealCAGR) {
		t.Errorf("real cagr %f", r.RealCAGR)
	}

	// Window inside one month: zero months, real == nominal.
	one, err := e.bm.RealReturn(e.ctx, benchmarks.RealParams{CodNeg: "PETR4", From: civil.Of(2024, 2, 1), To: civil.Of(2024, 2, 29)})
	if err != nil {
		t.Fatal(err)
	}
	if one.Inflation.Months != 0 || one.Inflation.Accumulated != 0 || !near(one.RealTotalReturn, one.Nominal.TotalReturn, 1e-12) || one.Clipped {
		t.Errorf("single month: %+v", *one)
	}

	// A gap in the series is an error, not a silent skip.
	e.bm.ImportRates(e.ctx, "IPCA", []benchmarks.RatePoint{{civil.Of(2024, 5, 1), "0.5"}}, []byte("ipca2"), "sgs433")
	if _, err := e.bm.RealReturn(e.ctx, benchmarks.RealParams{CodNeg: "PETR4"}); err == nil {
		t.Error("gap (April missing) accepted")
	}
}
