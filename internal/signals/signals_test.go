package signals_test

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/signals"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

func setup(t *testing.T, closes []dec.Cents) (*signals.Service, *events.Service, civil.Date) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var qs []cotahist.Quote
	d := civil.Of(2024, 1, 2)
	var last civil.Date
	for _, c := range closes {
		for d.IsWeekend() {
			d = d.AddDays(1)
		}
		q := cotahisttest.Cash("PETR4", d, c)
		q.PreAbe = c
		qs = append(qs, q)
		last = d
		d = d.AddDays(1)
	}
	p := filepath.Join(dir, "q.txt")
	os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644)
	if _, err := ingest.New(db).ImportFile(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	q, ev := query.New(db), events.New(db)
	return signals.New(q, ev), ev, last
}

func byName(res *signals.Result) map[string]signals.Signal {
	m := map[string]signals.Signal{}
	for _, s := range res.Signals {
		m[s.Name] = s
	}
	return m
}

func missing(res *signals.Result, name string) bool {
	for _, u := range res.Unavailable {
		if u.Name == name {
			return true
		}
	}
	return false
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestSignalsWithSplitAndDividend(t *testing.T) {
	// 300 observations (2024-01-02 → early 2025): 30 at 40.00 then a 1:10
	// split, 250 rising from 4.00 to 4.27, and 20 falling from 4.40 to 4.21
	// (a drawdown). The 252-observation window excludes the 40.00 stretch.
	var closes []dec.Cents
	for i := 0; i < 30; i++ {
		closes = append(closes, 4000)
	}
	for i := 0; i < 250; i++ {
		closes = append(closes, dec.Cents(400+i/9)) // 4.00 → 4.27
	}
	for i := 0; i < 20; i++ {
		closes = append(closes, dec.Cents(440-i)) // 4.40 → 4.21
	}
	svc, ev, last := setup(t, closes)
	ctx := context.Background()
	// The split's com date is observation #30's date (ex = #31).
	com := civil.Of(2024, 1, 2)
	n := 0
	for d := civil.Of(2024, 1, 2); n < 30; d = d.AddDays(1) {
		if !d.IsWeekend() {
			n++
			com = d
		}
	}
	if _, err := ev.Add(ctx, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeSplit, ComDate: com, FactorNum: 10, FactorDen: 1, Reason: "t"}); err != nil {
		t.Fatal(err)
	}
	// A dividend of 0.20 with com date 100 days before the last observation.
	divCom := last.AddDays(-100)
	for divCom.IsWeekend() {
		divCom = divCom.AddDays(-1)
	}
	if _, err := ev.Add(ctx, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeDividend, ComDate: divCom, Value: "0.2", PaymentDate: last.AddDays(30), Reason: "t"}); err != nil {
		t.Fatal(err)
	}

	res, err := svc.Compute(ctx, signals.Params{CodNeg: "PETR4", Today: last.AddDays(3)})
	if err != nil {
		t.Fatal(err)
	}
	sig := byName(res)
	for _, s := range res.Signals {
		if err := signals.CheckName(s.Name); err != nil {
			t.Error(err)
		}
	}
	if res.AsOf != last || sig["last_close"].Value != 4.21 {
		t.Errorf("as_of/last: %s %v", res.AsOf, sig["last_close"])
	}
	// Raw 52w window: max 4.40, min 4.00 (the 40.00 rows are older than 252 obs).
	if h := sig["distance_from_52w_high"]; !near(h.Value, 4.21/4.40-1, 1e-9) || h.Source != "raw" {
		t.Errorf("52w high: %+v", h)
	}
	if sig["at_52w_high"].Value != 0 || sig["at_52w_low"].Value != 0 {
		t.Errorf("at_52w flags: %v %v", sig["at_52w_high"].Value, sig["at_52w_low"].Value)
	}
	// Adjusted return over 252 obs ignores the split: base is 4.00-equivalent.
	r252 := sig["return_252d"]
	if r252.Source != "adjusted" || r252.Value > 0.2 || r252.Value < 0 {
		t.Errorf("return_252d: %+v", r252)
	}
	// Drawdown from the adjusted peak (4.40 → 4.21, then dividend-adjusted).
	if dd := sig["drawdown_from_peak"]; dd.Value >= 0 || dd.Value < -0.1 {
		t.Errorf("drawdown: %+v", dd)
	}
	if _, ok := sig["distance_from_sma_200"]; !ok {
		t.Errorf("sma200 missing: %+v", res.Unavailable)
	}
	// Yield: 0.20 / 4.21.
	if y := sig["trailing_yield_12m"]; !near(y.Value, 0.2/4.21, 1e-9) || sig["trailing_distributions_12m"].Detail["count"] != 1 {
		t.Errorf("yield: %+v dist=%+v", y, sig["trailing_distributions_12m"])
	}
	// PRD-F12: the count is a signal of its own, and the median financial
	// volume of the last 21 observations (500,000 units a day at 4.21–4.40).
	if c := sig["distributions_count_12m"]; c.Value != 1 || c.Unit != "count" || c.Source != "events" {
		t.Errorf("distributions count: %+v", c)
	}
	if v := sig["median_volume_21d"]; v.Unit != "brl" || v.Source != "raw" || v.Value < 4.21*500000 || v.Value > 4.40*500000 {
		t.Errorf("median volume: %+v", v)
	}
	// Every scalar signal is declared in signals.Scalar, and only those.
	for _, s := range res.Signals {
		structured := s.Name == "last_distribution" || s.Name == "upcoming_payments"
		if signals.IsScalar(s.Name) == structured {
			t.Errorf("%s: scalar declaration does not match", s.Name)
		}
	}
	if up := sig["upcoming_payments"]; up.Value != 1 {
		t.Errorf("upcoming: %+v", up)
	}
	if d := sig["days_since_last_observation"]; d.Value < 1 || d.Value > 3 {
		t.Errorf("days since: %+v", d)
	}
	// The series crosses into 2025, so YTD is measured against the last
	// close of 2024.
	if ytd, ok := sig["return_ytd"]; !ok || ytd.Source != "adjusted" || !strings.HasPrefix(ytd.Window, "since 2024-12-") {
		t.Errorf("return_ytd: %+v (unavailable=%v)", ytd, res.Unavailable)
	}
}

func TestShortSeriesReportsUnavailable(t *testing.T) {
	svc, _, _ := setup(t, []dec.Cents{100, 101, 102, 103, 104, 105, 106, 107, 108, 109})
	res, err := svc.Compute(context.Background(), signals.Params{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	sig := byName(res)
	if _, ok := sig["return_21d"]; ok || !missing(res, "return_21d") {
		t.Error("return_21d should be unavailable")
	}
	if !missing(res, "distance_from_sma_200") || !missing(res, "realized_volatility_63d") || !missing(res, "trailing_distributions_12m") ||
		!missing(res, "trailing_yield_12m") || !missing(res, "distributions_count_12m") || !missing(res, "median_volume_21d") {
		t.Errorf("unavailable list: %+v", res.Unavailable)
	}
	if _, ok := sig["last_close"]; !ok {
		t.Error("last_close always present")
	}
	if sig["at_52w_high"].Value != 1 {
		t.Error("rising series ends at its high")
	}
}

func TestVocabulary(t *testing.T) {
	for _, bad := range []string{"buy_signal", "oversold_rsi", "strong_trend", "score_total", "price_target", "top_yield", "best_return", "worst_drawdown", "yield_rank", "ranking_12m", "stock_pick", "winner_52w"} {
		if err := signals.CheckName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, ok := range []string{"distance_from_sma_200", "drawdown_from_peak", "trailing_yield_12m", "at_52w_high", "median_volume_21d", "distributions_count_12m"} {
		if err := signals.CheckName(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
}
