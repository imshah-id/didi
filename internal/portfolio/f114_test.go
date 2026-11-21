package portfolio_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/portfolio"
)

const hglg = "BRHGLGCTF003"

var movHeader = []any{"Entrada/Saída", "Data", "Movimentação", "Produto", "Instituição", "Quantidade", "Preço unitário", "Valor da Operação"}

// TestImportB3Movimentacao covers the reconciliation rules of PRD-F11 §7.4:
// incomes replace estimates (same date or within the window), stock events
// and fractions are matched to the base, settlements are skipped unless
// asked for, broker transfers pair up, and everything else is listed.
func TestImportB3Movimentacao(t *testing.T) {
	e := newEnv(t)
	e.seed("COTAHIST.FII", []cotahist.Quote{quote("HGLG11", hglg, "CI", "12", d(2024, 1, 2))})
	write := func(name string, content []byte) string {
		p := filepath.Join(e.dir, name)
		if err := os.WriteFile(p, content, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	has := func(list []string, substr string) bool {
		for _, s := range list {
			if strings.Contains(s, substr) {
				return true
			}
		}
		return false
	}

	// Book: 105 PETR4 and 10 HGLG11 bought on 01-02; split 2:1 (ex 01-04) → 210;
	// JCP 0.10 com 01-05 paid 01-08 (210 × 0.10 = 21.00, net 17.85); bonus 21/20
	// (ex 01-09) → 220 + 0.5 pending; dividend 0.50 com 01-10 paid 01-15 (110.00).
	e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2024, 1, 2), CodNeg: "PETR4", Quantity: 105, Price: 1000})
	e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2024, 1, 2), CodNeg: "HGLG11", Quantity: 10, Price: 1000})
	mustEv := func(n events.NewEvent) *events.Event {
		ev, err := e.ev.Add(e.ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	split := mustEv(events.NewEvent{ISIN: petr, Type: events.TypeSplit, ComDate: d(2024, 1, 3), FactorNum: 2, FactorDen: 1, Reason: "AGE"})
	mustEv(events.NewEvent{ISIN: petr, Type: events.TypeJCP, ComDate: d(2024, 1, 5), PaymentDate: d(2024, 1, 8), Value: "0.10", Reason: "RCA"})
	bonus := mustEv(events.NewEvent{ISIN: petr, Type: events.TypeBonus, ComDate: d(2024, 1, 8), FactorNum: 21, FactorDen: 20, Reason: "AGE"})
	mustEv(events.NewEvent{ISIN: petr, Type: events.TypeDividend, ComDate: d(2024, 1, 10), PaymentDate: d(2024, 1, 15), Value: "0.50", Reason: "RCA"})
	before := e.positions(d(2024, 1, 16))
	if before.Positions[0].Quantity != 220 || len(before.Positions[0].Fractions) != 1 || before.Positions[0].IncomeEstimated != 1785+11000 {
		t.Fatalf("book before: %+v", before.Positions[0])
	}

	x := buildXLSX(t, [][]any{
		{"Extrato de Movimentação"}, // a title row above the header
		movHeader,
		{"Credito", "02/01/2024", "Transferência - Liquidação", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", 105, 10.0, 1050.0},
		{"Credito", 45295, "Desdobro", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", 105, "-", "-"},                               // serial 2024-01-04
		{"Credito", "09/01/2024", "Juros Sobre Capital Próprio", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", 210, 0.085, 17.85}, // paid a day after the announced date
		{"Credito", "09/01/2024", "Bonificação em Ativos", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", 10, "-", "-"},
		{"Debito", "09/01/2024", "Fração em Ativos", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", "0,5", "-", "-"},
		{"Credito", "12/01/2024", "Leilão de Fração", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", "0,5", 6.0, 3.0},
		{"Credito", "15/01/2024", "Dividendo", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", 230, 0.5, 115.0}, // the extract says 230 units, the book holds 220
		{"Credito", "15/01/2024", "Rendimento", "HGLG11 - CSHG LOGISTICA FII", "XP INVESTIMENTOS", 10, 1.1, 11.0},
		{"Debito", "10/01/2024", "Transferência", "HGLG11 - CSHG LOGISTICA FII", "XP INVESTIMENTOS", 10, "-", "-"},
		{"Credito", "10/01/2024", "Transferência", "HGLG11 - CSHG LOGISTICA FII", "RICO", 10, "-", "-"},
		{"Debito", "11/01/2024", "Transferência", "HGLG11 - CSHG LOGISTICA FII", "RICO", 4, "-", "-"},
		{"Credito", "15/01/2024", "Rendimento", "Tesouro Selic 2027", "XP INVESTIMENTOS", "-", "-", 12.34},
		{"Credito", "16/01/2024", "Direitos de Subscrição - Não Exercido", "HGLG11 - CSHG LOGISTICA FII", "RICO", 2, "-", "-"},
		{"Credito", "16/01/2024", "Grupamento", "HGLG11 - CSHG LOGISTICA FII", "RICO", 1, "-", "-"},
		{"Credito", "16/01/2024", "Empréstimo", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", 50, "-", "-"},
		{"Credito", "16/01/2024", "Atualização", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", 220, "-", "-"},
	})
	res, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: write("movimentacao-2024.xlsx", x), Format: "b3", Reason: "Área do Investidor"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "completed" || res.Extract != "movimentacao" || res.Created != 5 || res.Duplicates != 0 || res.Skipped != 10 || len(res.Skipped_) != 10 || len(res.Reconciled) != 5 || len(res.Warnings) != 5 {
		t.Fatalf("import: created=%d dup=%d skipped=%d reconciled=%d warnings=%d\n%s\n%s\n%s", res.Created, res.Duplicates, res.Skipped, len(res.Reconciled), len(res.Warnings),
			strings.Join(res.Skipped_, "\n"), strings.Join(res.Reconciled, "\n"), strings.Join(res.Warnings, "\n"))
	}
	for _, want := range []string{"Transferência - Liquidação", "between brokers (XP INVESTIMENTOS → RICO)", "not a B3 ticker", "subscription rights", "outside the model", "stays pending", "reorganisation"} {
		if !has(res.Skipped_, want) {
			t.Errorf("skipped lacks %q: %v", want, res.Skipped_)
		}
	}
	for _, want := range []string{"Desdobro PETR4 on 2024-01-04", "confirmed event #" + itoa(split.ID), "confirmed event #" + itoa(bonus.ID), "pending fraction 0.5 of event #" + itoa(bonus.ID), "Juros Sobre Capital Próprio · 210 × 0.085 PETR4 17.85 on 2024-01-09 replaces", "Dividendo · 230 × 0.5 PETR4 115.00 on 2024-01-15 replaces"} {
		if !has(res.Reconciled, want) {
			t.Errorf("reconciled lacks %q: %v", want, res.Reconciled)
		}
	}
	for _, want := range []string{"paid Dividendo · 230 × 0.5 on 230 units of PETR4, the book held 220", "Rendimento · 10 × 1.1 HGLG11 11.00 on 2024-01-15 has no estimate", "no grupamento event", "Atualização PETR4", "1 'Transferência - Liquidação' line(s) skipped"} {
		if !has(res.Warnings, want) {
			t.Errorf("warnings lack %q: %v", want, res.Warnings)
		}
	}

	mv, _ := e.pf.Movements(e.ctx, portfolio.MovementsParams{})
	var types []string
	for _, m := range mv.Movements {
		if m.Source == "b3_extrato" {
			types = append(types, m.TradeDate.String()+" "+m.Type+" "+m.CodNeg)
		}
	}
	if strings.Join(types, ", ") != "2024-01-09 provento_recebido PETR4, 2024-01-11 transferencia_saida HGLG11, 2024-01-12 venda_fracao PETR4, 2024-01-15 provento_recebido PETR4, 2024-01-15 provento_recebido HGLG11" {
		t.Errorf("movements: %v", types)
	}

	// Estimates superseded (the JCP one a day apart), fraction gone, HGLG11 income counted as recorded.
	r := e.positions(d(2024, 1, 16))
	p := r.Positions[0]
	// Fraction cost: 0.5 / 220.5 × 1050.00 = 2.38; auction 3.00 → realized 0.62.
	if p.Quantity != 220 || len(p.Fractions) != 0 || p.IncomeEstimated != 0 || p.IncomeRecorded != 1785+11500 || p.Realized != 300-238 {
		t.Errorf("PETR4 after: %+v", p)
	}
	h := r.Positions[1]
	if h.CodNeg != "HGLG11" || h.Quantity != 6 || h.IncomeRecorded != 1100 || r.TransfersOut != 4000 {
		t.Errorf("HGLG11 after: %+v transfers_out=%v", h, r.TransfersOut)
	}
	if r.Cash != 1785+300+11500+1100 {
		t.Errorf("cash: %v", r.Cash)
	}
	inc, _ := e.pf.Income(e.ctx, portfolio.IncomeParams{})
	var superseded int
	for _, it := range inc.Items {
		if it.Superseded {
			superseded++
			if it.SupersededBy == nil || !strings.Contains(it.Description, "#"+itoa(*it.SupersededBy)) {
				t.Errorf("superseded item without the movement: %+v", it)
			}
		}
	}
	if superseded != 2 || inc.TotalRecorded != 1785+11500+1100 || inc.TotalEstimated != 0 {
		t.Errorf("income: superseded=%d %+v", superseded, inc)
	}

	// Same file again: noop. Overlapping csv export: duplicates, nothing doubled.
	if res2, _ := e.pf.Import(e.ctx, portfolio.ImportParams{Path: filepath.Join(e.dir, "movimentacao-2024.xlsx"), Format: "b3"}); res2.Status != "noop" {
		t.Errorf("noop: %+v", *res2)
	}
	csvText := "\ufeffEntrada/Saída;Data;Movimentação;Produto;Instituição;Quantidade;Preço unitário;Valor da Operação\r\n" +
		"Credito;15/01/2024;Dividendo;PETR4 - PETROBRAS PN N2;XP INVESTIMENTOS;230;R$ 0,50;R$ 115,00\r\n" +
		"Credito;12/01/2024;Leilão de Fração;PETR4 - PETROBRAS PN N2;XP INVESTIMENTOS;0,5;6,00;3,00\r\n"
	res3, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: write("movimentacao-b.csv", []byte(csvText)), Format: "b3"})
	if err != nil {
		t.Fatal(err)
	}
	if res3.Created != 0 || res3.Duplicates != 1 || !has(res3.Skipped_, "no pending fraction") {
		t.Errorf("overlap: %+v", *res3)
	}

	// Settlements: with --with-trades, a trade already recorded by its trade
	// date is a duplicate; a new one is recorded on the settlement date.
	csvTrades := "Entrada/Saída;Data;Movimentação;Produto;Instituição;Quantidade;Preço unitário;Valor da Operação\n" +
		"Credito;04/01/2024;Transferência - Liquidação;PETR4 - PETROBRAS PN N2;XP INVESTIMENTOS;105;10,00;1050,00\n" +
		"Debito;12/01/2024;Transferência - Liquidação;PETR4 - PETROBRAS PN N2;XP INVESTIMENTOS;10;6,20;62,00\n"
	res4, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: write("liquidacoes.csv", []byte(csvTrades)), Format: "b3", WithTrades: true})
	if err != nil {
		t.Fatal(err)
	}
	if res4.Created != 1 || res4.Duplicates != 1 || res4.Skipped != 0 {
		t.Errorf("with trades: %+v", *res4)
	}
	r = e.positions(d(2024, 1, 16))
	if r.Positions[0].Quantity != 210 {
		t.Errorf("after settlement sale: %+v", r.Positions[0])
	}
	mv, _ = e.pf.Movements(e.ctx, portfolio.MovementsParams{From: d(2024, 1, 12), To: d(2024, 1, 12)})
	if len(mv.Movements) != 2 || mv.Movements[1].Type != "venda" || !strings.Contains(mv.Movements[1].Note, "liquidação") {
		t.Errorf("settlement movement: %+v", mv.Movements)
	}
	// Without the flag the same file has nothing to import.
	if _, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: write("liquidacoes-2.csv", []byte(csvTrades+"\n")), Format: "b3"}); err == nil || !strings.Contains(err.Error(), "no importable line") {
		t.Errorf("settlements without the flag: %v", err)
	}

	// Rejections: unknown column; a flow that is neither credit nor debit.
	for name, content := range map[string][]byte{
		"column.csv": []byte("Entrada/Saída;Data;Movimentação;Produto;Instituição;Quantidade;Preço unitário;Valor da Operação;Taxa\nCredito;15/01/2024;Dividendo;PETR4 - X;XP;1;1,00;1,00;0\n"),
		"flow.csv":   []byte("Entrada/Saída;Data;Movimentação;Produto;Instituição;Quantidade;Preço unitário;Valor da Operação\nTalvez;15/01/2024;Dividendo;PETR4 - X;XP;1;1,00;1,00\n"),
	} {
		if _, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: write(name, content), Format: "b3"}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// The share-event lines of the statement are checked against any share event
// of the ISIN, whatever its type and status (PRD-F13 §3.2): the type of a
// detector proposal is a guess from the price ratio, and a rejected proposal
// that the statement contradicts deserves to be pointed out.
func TestImportB3MovimentacaoReconcilesByISINNotByType(t *testing.T) {
	e := newEnv(t)
	e.seed("COTAHIST.FII", []cotahist.Quote{quote("HGLG11", hglg, "CI", "12", d(2024, 1, 2))})
	e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2024, 1, 2), CodNeg: "PETR4", Quantity: 100, Price: 1000})
	e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2024, 1, 2), CodNeg: "HGLG11", Quantity: 10, Price: 1000})
	propose := func(isin, typ, ex string, num, den int64) int64 {
		r, err := e.db.Exec(`INSERT INTO events(isin, type, com_date, ex_date, ex_date_derived, currency, factor_num, factor_den, status, source, created_at)
			VALUES (?, ?, ?, ?, 0, 'R$', ?, ?, 'proposto', 'detector', 'now')`, isin, typ, ex, ex, num, den)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	// The detector read a halving of PETR4 as a 1:2 split; the statement
	// calls it a bonus. Same event, another name.
	split := propose(petr, events.TypeSplit, "2024-01-04", 2, 1)
	// A proposal for HGLG11 that somebody rejected; the statement shows the
	// event happened.
	rejected := propose(hglg, events.TypeReverseSplit, "2024-01-16", 1, 10)
	if err := e.ev.Reject(e.ctx, rejected, "looked like a price move"); err != nil {
		t.Fatal(err)
	}

	x := buildXLSX(t, [][]any{
		movHeader,
		{"Credito", "04/01/2024", "Bonificação em Ativos", "PETR4 - PETROBRAS PN N2", "XP INVESTIMENTOS", 100, "-", "-"},
		{"Credito", "15/01/2024", "Rendimento", "HGLG11 - CSHG LOGISTICA FII", "RICO", 10, 1.1, 11.0}, // an importable line: a statement of events only is refused
		{"Credito", "16/01/2024", "Grupamento", "HGLG11 - CSHG LOGISTICA FII", "RICO", 1, "-", "-"},
	})
	p := filepath.Join(e.dir, "movimentacao-2024.xlsx")
	if err := os.WriteFile(p, x, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: p, Format: "b3", Reason: "Área do Investidor"})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(res.Warnings, "\n")
	for _, want := range []string{
		"event #" + itoa(split) + " (desdobramento, ex 2024-01-04, 2/1) has status 'proposto'",
		"the base has it as desdobramento and the statement as bonificacao",
		"event #" + itoa(rejected) + " (grupamento, ex 2024-01-16, 1/10) was REJECTED, but the statement shows a grupamento there",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("warnings lack %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "nor any other share event") {
		t.Errorf("an existing event was reported as missing:\n%s", all)
	}
}
