package indicators_test

import (
	"math"
	"testing"

	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/types/civil"
)

func series(start civil.Date, closes ...float64) []indicators.Point {
	var out []indicators.Point
	d := start
	for _, c := range closes {
		for d.IsWeekend() {
			d = d.AddDays(1)
		}
		out = append(out, indicators.Point{Date: d, Close: c})
		d = d.AddDays(1)
	}
	return out
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestSummary(t *testing.T) {
	// 100 → 110 → 99 → 120 over four weekdays.
	s := series(civil.Of(2024, 1, 2), 100, 110, 99, 120)
	sum := indicators.Summarize(s, indicators.Params{})
	if sum.Observations != 4 || sum.FirstClose != 100 || sum.LastClose != 120 {
		t.Fatalf("basic: %+v", sum)
	}
	if !near(sum.TotalReturn, 0.20, 1e-12) {
		t.Errorf("total return %f", sum.TotalReturn)
	}
	// Max drawdown: peak 110 (Jan 3) → trough 99 (Jan 4) = −10%.
	if !near(sum.MaxDrawdown, -0.10, 1e-12) || sum.MaxDrawdownPeak != civil.Of(2024, 1, 3) || sum.MaxDrawdownLow != civil.Of(2024, 1, 4) {
		t.Errorf("drawdown %+v", sum)
	}
	if sum.High != 120 || sum.HighDate != civil.Of(2024, 1, 5) || sum.Low != 99 || sum.LowDate != civil.Of(2024, 1, 4) {
		t.Errorf("high/low %+v", sum)
	}
	if !near(sum.BestDay, 120.0/99-1, 1e-12) || !near(sum.WorstDay, 99.0/110-1, 1e-12) {
		t.Errorf("best/worst %f %f", sum.BestDay, sum.WorstDay)
	}
	// CAGR over 3 calendar days: (1.2)^(365.25/3) − 1, huge but well-defined.
	want := math.Pow(1.2, 365.25/3) - 1
	if !near(sum.CAGR, want, 1e-6) {
		t.Errorf("cagr %f want %f", sum.CAGR, want)
	}
	// Volatility: sample std of the three log returns × sqrt(252).
	lr := []float64{math.Log(1.1), math.Log(99.0 / 110), math.Log(120.0 / 99)}
	m := (lr[0] + lr[1] + lr[2]) / 3
	ss := 0.0
	for _, x := range lr {
		ss += (x - m) * (x - m)
	}
	if !near(sum.Volatility, math.Sqrt(ss/2)*math.Sqrt(252), 1e-9) {
		t.Errorf("vol %f", sum.Volatility)
	}
}

func TestSummaryDegenerate(t *testing.T) {
	if s := indicators.Summarize(nil, indicators.Params{}); s.Observations != 0 {
		t.Error("empty")
	}
	one := indicators.Summarize(series(civil.Of(2024, 1, 2), 50), indicators.Params{})
	if one.Observations != 1 || one.TotalReturn != 0 || one.CAGR != 0 || one.Volatility != 0 || one.High != 50 {
		t.Errorf("single: %+v", one)
	}
	// Unsorted input is sorted.
	s := series(civil.Of(2024, 1, 2), 100, 200)
	s[0], s[1] = s[1], s[0]
	if sum := indicators.Summarize(s, indicators.Params{}); !near(sum.TotalReturn, 1, 1e-12) {
		t.Errorf("unsorted: %+v", sum)
	}
}

func TestRolling(t *testing.T) {
	s := series(civil.Of(2024, 1, 2), 10, 20, 30, 40, 50, 60)
	rows := indicators.Roll(s, indicators.Params{Windows: []int{3}, VolWindow: 2})
	if len(rows) != 6 {
		t.Fatal(len(rows))
	}
	sma0, _ := rows[0].Average(3)
	if rows[0].Return != nil || sma0 != nil || rows[0].Volatility != nil || rows[0].Cumulative != 0 || rows[0].Drawdown != 0 {
		t.Errorf("row 0: %+v", rows[0])
	}
	if rows[1].Return == nil || !near(*rows[1].Return, 1, 1e-12) || !near(rows[1].Cumulative, 1, 1e-12) {
		t.Errorf("row 1: %+v", rows[1])
	}
	sma2, ema2 := rows[2].Average(3)
	if sma2 == nil || *sma2 != 20 || ema2 == nil || *ema2 != 20 { // seeded
		t.Errorf("row 2 sma/ema: %v %v", sma2, ema2)
	}
	// EMA(3) at row 3: alpha 0.5 → 0.5*40 + 0.5*20 = 30; SMA(3) = 30.
	sma3, ema3 := rows[3].Average(3)
	if *sma3 != 30 || !near(*ema3, 30, 1e-12) {
		t.Errorf("row 3: sma=%v ema=%v", *sma3, *ema3)
	}
	if len(rows[3].Averages) != 1 || rows[3].Averages[0].Window != 3 {
		t.Errorf("averages shape: %+v", rows[3].Averages)
	}
	// Rolling vol over the last two log returns appears from row 2.
	if rows[1].Volatility != nil || rows[2].Volatility == nil {
		t.Errorf("vol readiness: %v %v", rows[1].Volatility, rows[2].Volatility)
	}
	// Monotonic rise: drawdown always 0.
	for _, r := range rows {
		if r.Drawdown != 0 {
			t.Errorf("drawdown %f on %s", r.Drawdown, r.Date)
		}
	}
	// A fall shows a drawdown from the peak.
	s2 := series(civil.Of(2024, 1, 2), 100, 80, 90)
	r2 := indicators.Roll(s2, indicators.Params{})
	if !near(r2[1].Drawdown, -0.2, 1e-12) || !near(r2[2].Drawdown, -0.1, 1e-12) {
		t.Errorf("drawdown series: %f %f", r2[1].Drawdown, r2[2].Drawdown)
	}
}
