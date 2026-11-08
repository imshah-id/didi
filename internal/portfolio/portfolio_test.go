package portfolio_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

const petr = "BRPETRACNOR1"

type env struct {
	t   *testing.T
	dir string
	db  *store.DB
	ev  *events.Service
	pf  *portfolio.Service
	ctx context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := &env{t: t, dir: dir, db: db, ev: events.New(db), pf: portfolio.New(db), ctx: context.Background()}
	// PETR4 on the 11 weekdays from 2024-01-02 to 2024-01-16, close 10.00 then 6.00 after the 2:1 split.
	closes := []dec.Cents{1000, 1000, 500, 600, 600, 600, 620, 620, 620, 630, 640}
	var qs []cotahist.Quote
	d := civil.Of(2024, 1, 2)
	for _, c := range closes {
		for d.IsWeekend() {
			d = d.AddDays(1)
		}
		qs = append(qs, cotahisttest.Cash("PETR4", d, c))
		d = d.AddDays(1)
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

func (e *env) add(n portfolio.NewMovement) *portfolio.Movement {
	e.t.Helper()
	m, err := e.pf.Add(e.ctx, n)
	if err != nil {
		e.t.Fatalf("add %+v: %v", n, err)
	}
	return m
}

func (e *env) positions(at civil.Date) *portfolio.PositionsResult {
	e.t.Helper()
	r, err := e.pf.Positions(e.ctx, portfolio.PositionsParams{At: at})
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func d(y, m, dd int) civil.Date { return civil.Of(y, time.Month(m), dd) }

func TestBookAcceptanceScenarios(t *testing.T) {
	e := newEnv(t)

	// Buy 100 @ 10.00 + 5.00 fees: implicit deposit of 1005.00, cash back to zero.
	buy := e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2024, 1, 2), CodNeg: "petr4", Quantity: 100, Price: 1000, Fees: 500, Account: "XP"})
	if buy.ISIN != petr || buy.Status != "ativo" || buy.Source != "manual" {
		t.Fatalf("movement: %+v", *buy)
	}
	r := e.positions(d(2024, 1, 2))
	if len(r.Positions) != 1 || r.Positions[0].Quantity != 100 || r.Positions[0].Cost != 100500 || r.Positions[0].AveragePrice != "10.0500" ||
		r.Cash != 0 || r.ImplicitDeposits != 100500 || len(r.Flows) != 1 || !r.Flows[0].Implicit || r.Portfolio.Name != "principal" {
		t.Fatalf("after buy: %+v flows=%+v", r.Positions, r.Flows)
	}
	if *r.Positions[0].MarketValue != 100000 || *r.Positions[0].Unrealized != -500 {
		t.Errorf("valuation: %+v", r.Positions[0])
	}

	// Confirmed 2:1 split, com 2024-01-03 (ex derived 2024-01-04); sell 50 @ 6.00 on 01-05.
	split, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeSplit, ComDate: d(2024, 1, 3), FactorNum: 2, FactorDen: 1, Reason: "AGE"})
	if err != nil {
		t.Fatal(err)
	}
	sell := e.add(portfolio.NewMovement{Type: "venda", TradeDate: d(2024, 1, 5), CodNeg: "PETR4", Quantity: 50, Price: 600})
	r = e.positions(d(2024, 1, 5))
	p := r.Positions[0]
	if p.Quantity != 150 || p.Cost != 75375 || p.Realized != 4875 || p.AveragePrice != "5.0250" || r.Cash != 30000 || p.FeesInformed ||
		len(p.EventsApplied) != 1 || p.EventsApplied[0] != split.ID {
		t.Fatalf("after split+sell: %+v cash=%v", p, r.Cash)
	}

	// Bonus 5% (21/20) com 01-08 → ex 01-09: 157.5 → 157 + pending fraction 0.5; no unit value → cost unchanged, warning.
	bonus, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeBonus, ComDate: d(2024, 1, 8), FactorNum: 21, FactorDen: 20, Reason: "AGE"})
	if err != nil {
		t.Fatal(err)
	}
	r = e.positions(d(2024, 1, 9))
	p = r.Positions[0]
	if p.Quantity != 157 || len(p.Fractions) != 1 || p.Fractions[0].Quantity != "0.5" || p.Fractions[0].Cost != 239 || p.Cost != 75136 || p.AveragePrice != "4.7857" {
		t.Fatalf("after bonus: %+v", p)
	}
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "declares no unit value") {
		t.Errorf("bonus warning missing: %v", r.Warnings)
	}

	// Dividend 0.50 com 01-10 paid 01-15: 157 × 0.50 = 78.50 estimated, credited on the payment date.
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeDividend, ComDate: d(2024, 1, 10), PaymentDate: d(2024, 1, 15), Value: "0.50", Reason: "RCA"}); err != nil {
		t.Fatal(err)
	}
	if r = e.positions(d(2024, 1, 12)); r.Cash != 30000 || r.Positions[0].IncomeEstimated != 0 {
		t.Errorf("dividend credited before payment: cash=%v", r.Cash)
	}
	r = e.positions(d(2024, 1, 16))
	if r.Cash != 37850 || r.Positions[0].IncomeEstimated != 7850 || r.TotalIncomeEstimated != 7850 {
		t.Errorf("dividend estimate: cash=%v pos=%+v", r.Cash, r.Positions[0])
	}

	// Fraction auction proceeds 3.00: realized += 3.00 − 2.39.
	frac := e.add(portfolio.NewMovement{Type: "venda_fracao", TradeDate: d(2024, 1, 12), CodNeg: "PETR4", EventID: bonus.ID, Value: 300})
	r = e.positions(d(2024, 1, 16))
	p = r.Positions[0]
	if len(p.Fractions) != 0 || p.Realized != 4875+61 || r.Cash != 38150 || r.TotalRealized != 4936 {
		t.Errorf("after fraction sale: %+v cash=%v", p, r.Cash)
	}
	if *p.MarketValue != 157*640 || *p.Unrealized != 157*640-75136 || r.TotalValue != 157*640+38150 {
		t.Errorf("valuation at 01-16: %+v total=%v", p, r.TotalValue)
	}

	// Rejections: sale above the position, fraction of an unknown event, withdrawal above cash — nothing written.
	before, _ := e.pf.Movements(e.ctx, portfolio.MovementsParams{})
	for _, bad := range []portfolio.NewMovement{
		{Type: "venda", TradeDate: d(2024, 1, 16), CodNeg: "PETR4", Quantity: 1000, Price: 600},
		{Type: "venda", TradeDate: d(2024, 1, 3), CodNeg: "PETR4", Quantity: 100, Price: 1000}, // retroactive: makes 01-05 sale exceed
		{Type: "venda_fracao", TradeDate: d(2024, 1, 16), CodNeg: "PETR4", EventID: 999, Value: 100},
		{Type: "retirada", TradeDate: d(2024, 1, 16), Value: 1_000_000},
		{Type: "compra", TradeDate: d(2024, 1, 16), CodNeg: "NOPE3", Quantity: 1, Price: 100},
		{Type: "compra", TradeDate: d(2024, 1, 16), ISIN: "BRXXXXACNOR9", Quantity: 1, Price: 100},
		{Type: "aporte", TradeDate: d(2024, 1, 16), CodNeg: "PETR4", Value: 100},
	} {
		if _, err := e.pf.Add(e.ctx, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	after, _ := e.pf.Movements(e.ctx, portfolio.MovementsParams{})
	if len(after.Movements) != len(before.Movements) || after.Revision != before.Revision {
		t.Errorf("rejected movements left traces: %d → %d, revision %d → %d", len(before.Movements), len(after.Movements), before.Revision, after.Revision)
	}

	// Statement: event and income entries appear with the running cash.
	st, err := e.pf.Statement(e.ctx, portfolio.StatementParams{From: d(2024, 1, 4)})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, en := range st.Entries {
		kinds = append(kinds, en.Kind+":"+en.Type)
	}
	want := "event:desdobramento movement:venda event:bonificacao movement:venda_fracao income:dividendo"
	if strings.Join(kinds, " ") != want || st.Entries[len(st.Entries)-1].CashAfter != 38150 || st.Cash != 38150 {
		t.Errorf("statement: %v cash=%v", kinds, st.Cash)
	}

	// Cancelling the sale would orphan the fraction sale (210 shares, no fraction): refused. Cancel the fraction sale first.
	if err := e.pf.Cancel(e.ctx, sell.ID, "lançado em dobro"); err == nil {
		t.Fatal("cancel that breaks the book was accepted")
	}
	if err := e.pf.Cancel(e.ctx, frac.ID, "x"); err != nil {
		t.Fatal(err)
	}
	if err := e.pf.Cancel(e.ctx, sell.ID, "lançado em dobro"); err != nil {
		t.Fatal(err)
	}
	if err := e.pf.Cancel(e.ctx, sell.ID, "again"); err == nil {
		t.Error("double cancel accepted")
	}
	r = e.positions(d(2024, 1, 16))
	if r.Positions[0].Quantity != 210 || r.Positions[0].Realized != 0 || r.Cash != 210*50 {
		t.Errorf("after cancels: %+v cash=%v", r.Positions[0], r.Cash)
	}
	all, _ := e.pf.Movements(e.ctx, portfolio.MovementsParams{All: true})
	var cancelled int
	for _, m := range all.Movements {
		if m.Status == "cancelado" && m.Reason != "" {
			cancelled++
		}
	}
	if cancelled != 2 {
		t.Errorf("cancelled rows: %d", cancelled)
	}
	var changes int
	e.db.QueryRow(`SELECT COUNT(*) FROM movement_changes`).Scan(&changes)
	if changes != 5 { // 3 created + 2 cancelled
		t.Errorf("audit rows: %d", changes)
	}
}

func TestExplicitCashAndJCP(t *testing.T) {
	e := newEnv(t)
	e.add(portfolio.NewMovement{Type: "aporte", TradeDate: d(2024, 1, 2), Value: 200000})
	e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2024, 1, 2), CodNeg: "PETR4F", Quantity: 100, Price: 1000, Fees: 100}) // fractional ticker folds into PETR4
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeJCP, ComDate: d(2024, 1, 3), PaymentDate: d(2024, 1, 8), Value: "1.00", Reason: "RCA"}); err != nil {
		t.Fatal(err)
	}
	r := e.positions(d(2024, 1, 8))
	// 200000 − 100100 = 99900 cash; JCP 100 × 1.00 = 100.00 gross, 15% withheld in 2024 → 85.00
	if r.Cash != 99900+8500 || r.ImplicitDeposits != 0 || len(r.Flows) != 1 || r.Positions[0].CodNeg != "PETR4" || r.Positions[0].ISIN != petr {
		t.Errorf("explicit cash: cash=%v implicit=%v flows=%+v pos=%+v", r.Cash, r.ImplicitDeposits, r.Flows, r.Positions[0])
	}
	// A recorded provento on the same ISIN and payment date replaces the estimate.
	e.add(portfolio.NewMovement{Type: "provento_recebido", TradeDate: d(2024, 1, 8), CodNeg: "PETR4", Value: 8450, Note: "extrato"})
	r = e.positions(d(2024, 1, 8))
	if r.Cash != 99900+8450 || r.Positions[0].IncomeEstimated != 0 || r.Positions[0].IncomeRecorded != 8450 {
		t.Errorf("recorded overrides estimate: cash=%v pos=%+v", r.Cash, r.Positions[0])
	}
	// Withdrawal within cash is a flow; above it, an error.
	e.add(portfolio.NewMovement{Type: "retirada", TradeDate: d(2024, 1, 9), Value: 50000})
	if _, err := e.pf.Add(e.ctx, portfolio.NewMovement{Type: "retirada", TradeDate: d(2024, 1, 9), Value: 10_000_000}); err == nil {
		t.Error("withdrawal above cash accepted")
	}
	r = e.positions(d(2024, 1, 9))
	if r.Cash != 99900+8450-50000 || r.Withdrawals != 50000 || r.Deposits != 200000 {
		t.Errorf("withdrawal: cash=%v %+v", r.Cash, r)
	}
	// Named portfolios: unknown must be created first; created ones are listed.
	if _, err := e.pf.Add(e.ctx, portfolio.NewMovement{Portfolio: "filhos", Type: "aporte", TradeDate: d(2024, 1, 2), Value: 100}); err == nil {
		t.Error("unknown portfolio accepted")
	}
	if _, err := e.pf.CreatePortfolio(e.ctx, "filhos", "dos filhos"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pf.CreatePortfolio(e.ctx, "filhos", ""); err == nil {
		t.Error("duplicate portfolio accepted")
	}
	e.add(portfolio.NewMovement{Portfolio: "filhos", Type: "aporte", TradeDate: d(2024, 1, 2), Value: 100})
	lst, _ := e.pf.ListPortfolios(e.ctx)
	if len(lst.Portfolios) != 2 || lst.Portfolios[0].Name != "filhos" || lst.Portfolios[0].Movements != 1 || lst.Portfolios[1].Movements != 4 {
		t.Errorf("portfolios: %+v", lst.Portfolios)
	}
}

func TestImportCSV(t *testing.T) {
	e := newEnv(t)
	write := func(name, content string) string {
		p := filepath.Join(e.dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	br := "\ufeffdate;type;codneg;quantity;price;fees;value;account;note\r\n" +
		"02/01/2024;compra;PETR4;100;10,00;5,00;;XP;primeira compra\r\n" +
		"02/01/2024;compra;PETR4;100;10,00;5,00;;XP;segunda ordem igual (mantida)\r\n" +
		"05/01/2024;venda;PETR4;50;R$ 12,50;;;XP;\r\n" +
		"08/01/2024;aporte;;;;;1.000,00;;\r\n"
	res, err := e.pf.ImportCSV(e.ctx, "", write("mov.csv", br), "extrato da corretora")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "completed" || res.Lines != 4 || res.Created != 4 || res.Duplicates != 0 || res.Portfolio != "principal" {
		t.Fatalf("import: %+v", *res)
	}
	if res2, _ := e.pf.ImportCSV(e.ctx, "", filepath.Join(e.dir, "mov.csv"), ""); res2.Status != "noop" {
		t.Errorf("noop: %+v", *res2)
	}
	r := e.positions(d(2024, 1, 8))
	if r.Positions[0].Quantity != 150 || r.Positions[0].Cost != 150750 || r.Cash != 62500+100000 || r.Positions[0].Realized != 62500-50250 {
		t.Errorf("after csv: %+v cash=%v", r.Positions[0], r.Cash)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, "originals", "portfolio")); len(entries) != 1 {
		t.Errorf("original preserved: %d", len(entries))
	}
	// Overlap with existing rows: duplicates skipped, new line created.
	en := "date,type,isin,quantity,price\n2024-01-05,venda,BRPETRACNOR1,50,12.50\n2024-01-09,compra,BRPETRACNOR1,10,6.20\n"
	res3, err := e.pf.ImportCSV(e.ctx, "", write("more.csv", en), "")
	if err != nil {
		t.Fatal(err)
	}
	if res3.Created != 1 || res3.Duplicates != 1 {
		t.Errorf("overlap: %+v", *res3)
	}
	// Whole-file rejection: a bad line, a sale above the position, an unknown column — nothing written.
	before, _ := e.pf.Movements(e.ctx, portfolio.MovementsParams{})
	for name, content := range map[string]string{
		"bad":      "date,type,codneg,quantity,price\n2024-01-10,compra,PETR4,1,6.30\n2024-01-10,compra,PETR4,x,6.30\n",
		"oversold": "date,type,codneg,quantity,price\n2024-01-10,venda,PETR4,100000,6.30\n",
		"column":   "date,type,codneg,quantity,price,total\n2024-01-10,compra,PETR4,1,6.30,6.30\n",
		"empty":    "date,type\n",
	} {
		if _, err := e.pf.ImportCSV(e.ctx, "", write(name+".csv", content), ""); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	after, _ := e.pf.Movements(e.ctx, portfolio.MovementsParams{})
	var failed int
	e.db.QueryRow(`SELECT COUNT(*) FROM imports WHERE kind = 'portfolio_csv' AND status = 'failed'`).Scan(&failed)
	if len(after.Movements) != len(before.Movements) || failed != 0 {
		t.Errorf("rejected files left traces: movements %d → %d, failed import rows %d", len(before.Movements), len(after.Movements), failed)
	}
}
