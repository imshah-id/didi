package portfolio_test

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// perfEnv seeds PETR4 and BOVA11 on every weekday from 2024-01-02 to
// 2024-03-28 with deterministic closes: PETR4 = 10.00 + 0.01·i, BOVA11 =
// 100.00 + 0.10·i (i = 0 on the first day).
type perfEnv struct {
	*env
	days  []civil.Date
	petr  map[civil.Date]dec.Cents
	bova  map[civil.Date]dec.Cents
	bm    *benchmarks.Service
	index map[civil.Date]int
}

func newPerfEnv(t *testing.T) *perfEnv {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := &perfEnv{env: &env{t: t, dir: dir, db: db, ev: events.New(db), pf: portfolio.New(db), ctx: context.Background()},
		petr: map[civil.Date]dec.Cents{}, bova: map[civil.Date]dec.Cents{}, index: map[civil.Date]int{}}
	e.bm = benchmarks.New(db, query.New(db), e.ev)
	var qs []cotahist.Quote
	i := 0
	for d := civil.Of(2024, 1, 2); !d.After(civil.Of(2024, 3, 28)); d = d.AddDays(1) {
		if d.IsWeekend() {
			continue
		}
		p, b := dec.Cents(1000+i), dec.Cents(10000+10*i)
		qs = append(qs, cotahisttest.Cash("PETR4", d, p), cotahisttest.Cash("BOVA11", d, b))
		e.days = append(e.days, d)
		e.petr[d], e.bova[d], e.index[d] = p, b, i
		i++
	}
	p := filepath.Join(dir, "q.txt")
	if err := os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ingest.New(db).ImportFile(e.ctx, p); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *perfEnv) perf(p portfolio.PerformanceParams) *portfolio.PerformanceResult {
	e.t.Helper()
	r, err := e.pf.Performance(e.ctx, p)
	if err != nil {
		e.t.Fatalf("performance %+v: %v", p, err)
	}
	return r
}

func near(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

// PRD-F11 §8: one asset, one purchase at the close, no fees, no income →
// TWR equals the raw series return of the window, in both cash modes.
func TestTWRMatchesSingleAssetReturn(t *testing.T) {
	e := newPerfEnv(t)
	buy, end := e.days[1], e.days[len(e.days)-1]
	e.add(portfolio.NewMovement{Type: portfolio.TypeBuy, TradeDate: buy, CodNeg: "PETR4", Quantity: 100, Price: e.petr[buy]})
	want := float64(e.petr[end])/float64(e.petr[buy]) - 1

	for _, mode := range []string{portfolio.CashModeImplicit, portfolio.CashModeNone} {
		r := e.perf(portfolio.PerformanceParams{CashMode: mode, Rolling: true})
		if !near(r.TWR, want, 1e-12) {
			t.Errorf("%s: twr = %.8f, want %.8f", mode, r.TWR, want)
		}
		if r.BaseDate != e.days[0] || r.From != buy || r.To != end || r.Observations != len(e.days)-1 {
			t.Errorf("%s: window = %s/%s→%s (%d)", mode, r.BaseDate, r.From, r.To, r.Observations)
		}
		if r.StartValue != 0 || r.EndValue != 100*e.petr[end] || r.NetFlows != 100*e.petr[buy] {
			t.Errorf("%s: values start %s end %s flows %s", mode, r.StartValue, r.EndValue, r.NetFlows)
		}
		if r.Result.Total != 100*(e.petr[end]-e.petr[buy]) || r.Result.Realized != 0 || r.Result.Income != 0 || r.Result.Unrealized != r.Result.Total {
			t.Errorf("%s: result %+v", mode, r.Result)
		}
		// The first measured day has return 0 (bought at the close) and the
		// summary's total return equals the TWR.
		if first := r.Rolling[1]; first.Return == nil || *first.Return != 0 || first.Flow != 100*e.petr[buy] {
			t.Errorf("%s: first row %+v", mode, first)
		}
		if !near(r.Summary.TotalReturn, r.TWR, 1e-12) || r.Summary.Observations != len(e.days) {
			t.Errorf("%s: summary %+v", mode, r.Summary)
		}
		// One flow, implicit in implicit mode; the purchase itself in none mode.
		if len(r.Flows) != 1 || r.Flows[0].Implicit != (mode == portfolio.CashModeImplicit) || r.Flows[0].Amount != 100*e.petr[buy] {
			t.Errorf("%s: flows %+v", mode, r.Flows)
		}
		if mode == portfolio.CashModeImplicit && r.ImplicitDeposits != 100*e.petr[buy] {
			t.Errorf("implicit deposits = %s", r.ImplicitDeposits)
		}
		// MWR for a single flow is exact: (V/D)^(365.25/days) − 1.
		days := end.Time().Sub(buy.Time()).Hours() / 24
		wantMWR := math.Pow(float64(r.EndValue)/float64(r.NetFlows), 365.25/days) - 1
		if r.MWR == nil || !near(*r.MWR, wantMWR, 1e-9) {
			t.Errorf("%s: mwr = %v, want %.8f (%s)", mode, r.MWR, wantMWR, r.MWRNote)
		}
	}

	// 'from' after the first movement: the base is the trading day before
	// 'from', the index restarts at 1 and the opening value is a flow for MWR.
	from := e.days[20]
	r := e.perf(portfolio.PerformanceParams{From: from})
	if r.BaseDate != e.days[19] || r.StartValue != 100*e.petr[e.days[19]] || r.NetFlows != 0 {
		t.Errorf("windowed: base %s start %s flows %s", r.BaseDate, r.StartValue, r.NetFlows)
	}
	if want := float64(e.petr[end])/float64(e.petr[e.days[19]]) - 1; !near(r.TWR, want, 1e-12) {
		t.Errorf("windowed twr = %.8f, want %.8f", r.TWR, want)
	}
	// 'from' before the first movement is clipped with a warning.
	r = e.perf(portfolio.PerformanceParams{From: civil.Of(2023, 1, 1)})
	if r.From != buy || len(r.Warnings) == 0 || !strings.Contains(r.Warnings[0], "before the first movement") {
		t.Errorf("clipped from: %s %v", r.From, r.Warnings)
	}
}

// MWR with an explicit deposit, a purchase, a withdrawal and a sale: the
// returned rate zeroes the NPV of the declared flows plus the final value,
// and the result components add up.
func TestMWRAndComponents(t *testing.T) {
	e := newPerfEnv(t)
	d0, d10, d30, end := e.days[0], e.days[10], e.days[30], e.days[len(e.days)-1]
	e.add(portfolio.NewMovement{Type: portfolio.TypeDeposit, TradeDate: d0, Value: 1_000_000})                                          // 10,000.00
	e.add(portfolio.NewMovement{Type: portfolio.TypeBuy, TradeDate: d0, CodNeg: "PETR4", Quantity: 500, Price: e.petr[d0], Fees: 1000}) // 5,000.00 + 10.00
	e.add(portfolio.NewMovement{Type: portfolio.TypeWithdrawal, TradeDate: d10, Value: 100_000})                                        // 1,000.00
	e.add(portfolio.NewMovement{Type: portfolio.TypeSell, TradeDate: d30, CodNeg: "PETR4", Quantity: 200, Price: e.petr[d30], Fees: 500})

	r := e.perf(portfolio.PerformanceParams{Rolling: true})
	if r.Deposits != 1_000_000 || r.Withdrawals != 100_000 || r.ImplicitDeposits != 0 || r.NetFlows != 900_000 {
		t.Fatalf("flows: %+v", r)
	}
	// Cash: 10000 − 5010 − 1000 + (200 × close30 − 5) ; positions: 300 × close_end.
	proceeds := 200*int64(e.petr[d30]) - 500
	cash := 1_000_000 - 501_000 - 100_000 + proceeds
	if r.EndValue != dec.Cents(cash+300*int64(e.petr[end])) {
		t.Errorf("end value = %s", r.EndValue)
	}
	costOut := int64(math.Round(501_000.0 * 200 / 500))
	if r.Result.Realized != dec.Cents(proceeds-costOut) {
		t.Errorf("realized = %s, want %d", r.Result.Realized, proceeds-costOut)
	}
	if r.Result.Total != r.EndValue-r.StartValue-r.NetFlows || r.Result.Total != r.Result.Realized+r.Result.Income+r.Result.Unrealized {
		t.Errorf("components do not add up: %+v", r.Result)
	}
	// NPV of (−10000 at d0, +1000 at d10, +end at end) at the MWR is ~0.
	if r.MWR == nil {
		t.Fatalf("mwr missing: %s", r.MWRNote)
	}
	npv := func(rate float64) float64 {
		yrs := func(d civil.Date) float64 { return d.Time().Sub(d0.Time()).Hours() / 24 / 365.25 }
		return -10000/math.Pow(1+rate, yrs(d0)) + 1000/math.Pow(1+rate, yrs(d10)) + float64(r.EndValue)/100/math.Pow(1+rate, yrs(end))
	}
	if v := npv(*r.MWR); math.Abs(v) > 1e-4 {
		t.Errorf("npv at mwr %.6f = %.6f", *r.MWR, v)
	}
	// Cash at 0% dilutes the TWR: the portfolio return is below PETR4's.
	asset := float64(e.petr[end])/float64(e.petr[d0]) - 1
	if r.TWR <= 0 || r.TWR >= asset {
		t.Errorf("twr %.6f should be between 0 and the asset's %.6f", r.TWR, asset)
	}
	// The withdrawal day carries a negative flow and the sale day none (cash stays inside).
	for _, row := range r.Rolling {
		switch row.Date {
		case d10:
			if row.Flow != -100_000 {
				t.Errorf("withdrawal day flow = %s", row.Flow)
			}
		case d30:
			if row.Flow != 0 {
				t.Errorf("sale day flow = %s", row.Flow)
			}
		}
	}

	// Cash mode none: the deposit and withdrawal are ignored, the purchase is
	// an inflow, the sale an outflow; income is zero; realized is the same.
	n := e.perf(portfolio.PerformanceParams{CashMode: portfolio.CashModeNone})
	if n.Deposits != 501_000 || n.Withdrawals != dec.Cents(proceeds) || n.EndValue != dec.Cents(300*int64(e.petr[end])) {
		t.Errorf("none: deposits %s withdrawals %s end %s", n.Deposits, n.Withdrawals, n.EndValue)
	}
	if n.Result.Realized != r.Result.Realized || n.Result.Income != 0 {
		t.Errorf("none: result %+v", n.Result)
	}
	if n.TWR <= r.TWR {
		t.Errorf("none twr %.6f should exceed implicit twr %.6f (no idle cash)", n.TWR, r.TWR)
	}
}

func TestBenchmarkAndRealLegs(t *testing.T) {
	e := newPerfEnv(t)
	buy, end := e.days[1], e.days[len(e.days)-1]
	e.add(portfolio.NewMovement{Type: portfolio.TypeBuy, TradeDate: buy, CodNeg: "PETR4", Quantity: 100, Price: e.petr[buy]})

	// Ticker benchmark: aligned on the base date and every measured day.
	r := e.perf(portfolio.PerformanceParams{Benchmark: "BOVA11"})
	b := r.Benchmark
	if b == nil || b.Observations != len(e.days) || b.Asset.Kind != "portfolio" || b.Benchmark.Name != "BOVA11" {
		t.Fatalf("benchmark = %+v", b)
	}
	if want := float64(e.bova[end])/float64(e.bova[e.days[0]]) - 1; !near(b.Benchmark.Summary.TotalReturn, want, 1e-12) {
		t.Errorf("bova leg = %.8f, want %.8f", b.Benchmark.Summary.TotalReturn, want)
	}
	if !near(b.Asset.Summary.TotalReturn, r.TWR, 1e-12) || b.Revision != r.Revision {
		t.Errorf("asset leg = %.8f vs twr %.8f (rev %d/%d)", b.Asset.Summary.TotalReturn, r.TWR, b.Revision, r.Revision)
	}

	// CDI: no rates → declared error; with rates → rate-index leg.
	if _, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{Benchmark: "CDI"}); err == nil || !strings.Contains(err.Error(), "no rates") {
		t.Errorf("cdi without rates: %v", err)
	}
	var pts []benchmarks.RatePoint
	for _, d := range e.days {
		pts = append(pts, benchmarks.RatePoint{Date: d, Value: "0.05"})
	}
	if _, err := e.bm.ImportRates(e.ctx, "CDI", pts, []byte("cdi"), "cdi.json"); err != nil {
		t.Fatal(err)
	}
	r = e.perf(portfolio.PerformanceParams{Benchmark: "CDI"})
	if r.Benchmark == nil || r.Benchmark.Benchmark.Kind != "rate_index" || r.Benchmark.Beta != 0 {
		t.Fatalf("cdi benchmark = %+v", r.Benchmark)
	}
	if want := math.Pow(1.0005, float64(len(e.days)-1)) - 1; !near(r.Benchmark.Benchmark.Summary.TotalReturn, want, 1e-9) {
		t.Errorf("cdi leg = %.8f, want %.8f", r.Benchmark.Benchmark.Summary.TotalReturn, want)
	}

	// Real: IPCA for Jan–Mar 2024 → whole months after January: Feb and Mar.
	if _, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{Real: true}); err == nil || !strings.Contains(err.Error(), "inflation") {
		t.Errorf("real without ipca: %v", err)
	}
	ipca := []benchmarks.RatePoint{{Date: civil.Of(2024, 1, 1), Value: "0.42"}, {Date: civil.Of(2024, 2, 1), Value: "0.83"}, {Date: civil.Of(2024, 3, 1), Value: "0.16"}}
	if _, err := e.bm.ImportRates(e.ctx, "IPCA", ipca, []byte("ipca"), "ipca.json"); err != nil {
		t.Fatal(err)
	}
	r = e.perf(portfolio.PerformanceParams{Real: true})
	rl := r.Real
	if rl == nil || rl.Clipped || rl.Inflation.Months != 2 || !near(rl.Inflation.Accumulated, 1.0083*1.0016-1, 1e-12) {
		t.Fatalf("real = %+v", rl)
	}
	if !near(rl.NominalTotalReturn, r.TWR, 1e-12) || !near(rl.RealTotalReturn, (1+r.TWR)/(1.0083*1.0016)-1, 1e-12) {
		t.Errorf("real leg = %+v vs twr %.8f", rl, r.TWR)
	}
}

func TestIncomeReport(t *testing.T) {
	e := newEnv(t) // PETR4 2024-01-02..16, split 2:1 not added here
	e.add(portfolio.NewMovement{Type: portfolio.TypeBuy, TradeDate: d(2024, 1, 2), CodNeg: "PETR4", Quantity: 100, Price: 1000})
	// JCP 1.00 com 01-03 paid 01-08: gross 100, IRRF 15%, net 85.
	jcp, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeJCP, ComDate: d(2024, 1, 3), PaymentDate: d(2024, 1, 8), Value: "1.00", Reason: "RCA"})
	if err != nil {
		t.Fatal(err)
	}
	// Dividend 0.50 com 01-05 paid 01-10: 50.00 gross, but a recorded receipt
	// of 49.90 on 01-10 supersedes it.
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeDividend, ComDate: d(2024, 1, 5), PaymentDate: d(2024, 1, 10), Value: "0.50", Reason: "RCA"}); err != nil {
		t.Fatal(err)
	}
	e.add(portfolio.NewMovement{Type: portfolio.TypeIncomeReceived, TradeDate: d(2024, 1, 10), CodNeg: "PETR4", Value: 4990, Note: "extrato"})
	// Rendimento without payment date: credited on the ex date (01-12 → ex 01-15).
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeIncome, ComDate: d(2024, 1, 12), Value: "0.10", Reason: "RCA"}); err != nil {
		t.Fatal(err)
	}

	res, err := e.pf.Income(e.ctx, portfolio.IncomeParams{By: "type"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 4 {
		t.Fatalf("items = %d: %+v", len(res.Items), res.Items)
	}
	byType := map[string]portfolio.IncomeItem{}
	for _, it := range res.Items {
		if it.Superseded {
			byType["superseded"] = it
			continue
		}
		byType[it.Type] = it
	}
	if j := byType[events.TypeJCP]; j.EventID == nil || *j.EventID != jcp.ID || j.Quantity != 100 || j.Gross != 10000 || j.Withholding != 1500 || j.Net != 8500 || !j.Estimated || j.CreditedOn != "payment" {
		t.Errorf("jcp = %+v", j)
	}
	if s := byType["superseded"]; s.Type != events.TypeDividend || s.Gross != 5000 || s.Date != d(2024, 1, 10) {
		t.Errorf("superseded = %+v", s)
	}
	if rec := byType[portfolio.TypeIncomeReceived]; rec.Net != 4990 || rec.Estimated || rec.CreditedOn != "recorded" || !strings.Contains(rec.Description, "extrato") {
		t.Errorf("recorded = %+v", rec)
	}
	if inc := byType[events.TypeIncome]; inc.Net != 1000 || inc.CreditedOn != "ex" || inc.Date != d(2024, 1, 15) {
		t.Errorf("rendimento = %+v", inc)
	}
	if res.TotalGross != 10000+4990+1000 || res.TotalWithholding != 1500 || res.TotalNet != 8500+4990+1000 || res.TotalEstimated != 9500 || res.TotalRecorded != 4990 {
		t.Errorf("totals: gross %s irrf %s net %s est %s rec %s", res.TotalGross, res.TotalWithholding, res.TotalNet, res.TotalEstimated, res.TotalRecorded)
	}
	if len(res.Groups) != 3 || res.Groups[0].Key != events.TypeJCP || res.Groups[0].Net != 8500 {
		t.Errorf("groups = %+v", res.Groups)
	}
	// Window and month grouping.
	res, err = e.pf.Income(e.ctx, portfolio.IncomeParams{From: d(2024, 1, 9), By: "month"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 3 || len(res.Groups) != 1 || res.Groups[0].Key != "2024-01" || res.Groups[0].Net != 4990+1000 {
		t.Errorf("windowed = %+v / %+v", res.Items, res.Groups)
	}
	if _, err := e.pf.Income(e.ctx, portfolio.IncomeParams{By: "week"}); err == nil {
		t.Error("bad 'by' accepted")
	}
	// Positions agree with the report and performance counts the income.
	pos := e.positions(d(2024, 1, 16))
	if pos.TotalIncomeEstimated != 9500 || pos.TotalIncomeRecorded != 4990 || pos.Cash != 9500+4990 {
		t.Errorf("positions income est %s rec %s cash %s", pos.TotalIncomeEstimated, pos.TotalIncomeRecorded, pos.Cash)
	}
	perf, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{})
	if err != nil {
		t.Fatal(err)
	}
	if perf.Result.Income != 9500+4990 {
		t.Errorf("performance income = %s", perf.Result.Income)
	}
}

func TestInKindTransfersAreFlows(t *testing.T) {
	e := newEnv(t)
	e.add(portfolio.NewMovement{Type: portfolio.TypeTransferIn, TradeDate: d(2024, 1, 2), CodNeg: "PETR4", Quantity: 100, Value: 90000}) // cost 900.00
	e.add(portfolio.NewMovement{Type: portfolio.TypeTransferOut, TradeDate: d(2024, 1, 4), CodNeg: "PETR4", Quantity: 50})
	pos := e.positions(d(2024, 1, 4))
	if pos.TransfersIn != 90000 || pos.TransfersOut != 45000 || pos.Deposits != 0 || pos.Cash != 0 || len(pos.Flows) != 2 || !pos.Flows[0].InKind {
		t.Errorf("positions: in %s out %s deposits %s flows %+v", pos.TransfersIn, pos.TransfersOut, pos.Deposits, pos.Flows)
	}
	// Day 1: flow 900 (in kind), value 100 × 10.00 = 1000 → +11.11%. Day 2
	// flat. Day 3 (split-free base: close 5.00 is a real drop here) : out 50
	// at cost 450, value 50 × 5.00 = 250: (250) / (1000 − 450) − 1.
	r, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{To: d(2024, 1, 4), Rolling: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.TransfersIn != 90000 || r.TransfersOut != 45000 || r.NetFlows != 45000 || len(r.Flows) != 2 {
		t.Errorf("flows: %+v", r)
	}
	want := (1000.0 / 900) * (250.0 / (1000 - 450))
	if !near(r.TWR, want-1, 1e-12) {
		t.Errorf("twr = %.8f, want %.8f", r.TWR, want-1)
	}
	if r.Result.Total != 25000-45000 {
		t.Errorf("total = %s", r.Result.Total)
	}
}

func TestPerformanceErrors(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{}); err == nil || !strings.Contains(err.Error(), "no such portfolio") {
		t.Errorf("no portfolio: %v", err)
	}
	if _, err := e.pf.CreatePortfolio(e.ctx, "principal", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{}); err == nil || !strings.Contains(err.Error(), "no active movements") {
		t.Errorf("empty: %v", err)
	}
	e.add(portfolio.NewMovement{Type: portfolio.TypeBuy, TradeDate: d(2024, 1, 5), CodNeg: "PETR4", Quantity: 10, Price: 600})
	if _, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{CashMode: "cash"}); err == nil {
		t.Error("bad cash mode accepted")
	}
	if _, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{From: d(2024, 1, 10), To: d(2024, 1, 9)}); err == nil {
		t.Error("inverted window accepted")
	}
	if _, err := e.pf.Performance(e.ctx, portfolio.PerformanceParams{To: d(2024, 1, 4)}); err == nil {
		t.Error("'to' before the first movement accepted")
	}
	// Summary for status: counts only.
	sum, err := e.pf.Summary(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Portfolios != 1 || sum.Movements != 1 || sum.FirstDate != d(2024, 1, 5) || sum.LastDate != d(2024, 1, 5) {
		t.Errorf("summary = %+v", sum)
	}
}
