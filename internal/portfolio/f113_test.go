package portfolio_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// quote builds a cash-market quote with the identity the class table reads.
func quote(ticker, isin, especi, bdi string, on civil.Date) cotahist.Quote {
	q := cotahisttest.Cash(ticker, on, 1000)
	q.CodIsi, q.Especi, q.CodBDI = isin, especi, bdi
	return q
}

func (e *env) seed(name string, qs []cotahist.Quote) {
	e.t.Helper()
	p := filepath.Join(e.dir, name+".txt")
	if err := os.WriteFile(p, cotahisttest.Build(name, civil.Of(2026, 11, 6), qs), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if _, err := ingest.New(e.db).ImportFile(e.ctx, p); err != nil {
		e.t.Fatal(err)
	}
}

// TestAssetClassTable covers the §10.1 rules and the named cases (XPCA11,
// BTRA11, ESUD11, VHFA11, BBDC10), plus the manual override.
func TestAssetClassTable(t *testing.T) {
	e := newEnv(t)
	e.seed("COTAHIST.CLS", []cotahist.Quote{
		quote("BBDC10", "BRBBDCR14PR6", "ON REC NM", "10", d(2026, 9, 16)),
		quote("PETR1", "BRPETRDIR001", "DIR*PRE", "10", d(2024, 3, 5)),
		quote("VALE1", "BRVALEDIR002", "DIR ON", "12", d(2024, 3, 5)),
		quote("TAEE11", "BRTAEEUNT003", "UNT N2", "02", d(2024, 3, 5)),
		quote("AAPL34", "BRAAPLBDR004", "DRN", "34", d(2024, 3, 5)),
		quote("XPCA11", "BRXPCACTF004", "CI", "13", d(2024, 3, 5)),
		quote("XPCA11", "BRXPCACTF004", "CI", "14", d(2025, 11, 3)),
		quote("BTRA11", "BRBTRACTF000", "CI", "12", d(2024, 3, 5)),
		quote("BTRA11", "BRBTRACTF000", "CI", "14", d(2025, 11, 25)),
		quote("VHFA11", "BRVHFACTF008", "CI", "13", d(2025, 2, 12)),
		quote("VHFA11", "BRVHFACTF008", "CI", "12", d(2025, 10, 31)),
		quote("VHFA11", "BRVHFACTF008", "CI", "14", d(2025, 12, 1)),
		quote("ESUD11", "BRESUDCTF004", "CI", "14", d(2021, 1, 13)),
		quote("ESUD11", "BRESUDCTF004", "CI", "58", d(2024, 10, 18)),
		quote("BOVA11", "BRBOVACTF005", "CI", "14", d(2024, 3, 5)),
		quote("XBIT11", "BRXBITCTF001", "CI", "14", d(2025, 12, 12)),
		quote("FIDC11", "BRFIDCCTF006", "FIDC", "14", d(2024, 3, 5)),
		quote("BNS1", "BRBNSXBNS007", "BNS*PRE", "22", d(2024, 3, 5)),
	})
	want := map[string][2]string{ // ticker -> class, source
		"PETR4": {"acao", "rule"}, "BBDC10": {"recibo", "rule"}, "PETR1": {"direito", "rule"}, "VALE1": {"direito", "rule"},
		"TAEE11": {"unit", "rule"}, "AAPL34": {"bdr", "rule"}, "XPCA11": {"fiagro", "rule"}, "BTRA11": {"fii", "rule"}, "VHFA11": {"fii", "rule"},
		"ESUD11": {"etf", "rule"}, "BOVA11": {"etf", "rule"}, "XBIT11": {"cota", "rule"}, "FIDC11": {"desconhecida", "rule"}, "BNS1": {"bonus", "rule"},
	}
	for tk, w := range want {
		ac, err := e.pf.ClassOf(e.ctx, tk)
		if err != nil {
			t.Fatalf("%s: %v", tk, err)
		}
		if ac.Class != w[0] || ac.Source != w[1] {
			t.Errorf("%s: got %s/%s (%s), want %s/%s", tk, ac.Class, ac.Source, ac.Rule, w[0], w[1])
		}
		if (ac.Class == "cota" || ac.Class == "etf" || ac.Class == "desconhecida") && ac.Warning == "" {
			t.Errorf("%s: %s without warning", tk, ac.Class)
		}
	}
	if ac, _ := e.pf.ClassOf(e.ctx, "VHFA11"); strings.Join(ac.BDIs, ",") != "13,12,14" {
		t.Errorf("VHFA11 history: %v", ac.BDIs)
	}

	// Override: the person says XBIT11 is an ETF; the rule's answer stays visible.
	ac, err := e.pf.SetClass(e.ctx, "xbit11", "ETF", "Bitcoin ETF (prospecto)")
	if err != nil {
		t.Fatal(err)
	}
	if ac.Class != "etf" || ac.Source != "override" || ac.RuleClass != "cota" || ac.Note == "" || ac.Warning != "" {
		t.Errorf("override: %+v", *ac)
	}
	if _, err := e.pf.SetClass(e.ctx, "XBIT11", "cripto", ""); err == nil {
		t.Error("invalid class accepted")
	}
	if _, err := e.pf.SetClass(e.ctx, "NOPE3", "acao", ""); err == nil {
		t.Error("unknown ticker accepted")
	}
	// ISIN form, and the book listing.
	e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2026, 1, 5), ISIN: "BRXBITCTF001", Quantity: 10, Price: 1000})
	e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2024, 3, 5), CodNeg: "XPCA11", Quantity: 10, Price: 1000})
	cl, err := e.pf.Classes(e.ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cl.Classes) != 2 || cl.Classes[0].CodNeg != "XBIT11" || cl.Classes[0].Class != "etf" || cl.Classes[1].Class != "fiagro" || len(cl.Warnings) != 0 {
		t.Errorf("classes: %+v warnings=%v", cl.Classes, cl.Warnings)
	}
	rev := cl.Revision
	if ac, err = e.pf.UnsetClass(e.ctx, "BRXBITCTF001"); err != nil || ac.Class != "cota" || ac.Source != "rule" {
		t.Errorf("unset: %+v %v", ac, err)
	}
	if _, err := e.pf.UnsetClass(e.ctx, "XBIT11"); err == nil {
		t.Error("second unset accepted")
	}
	cl, _ = e.pf.Classes(e.ctx, "")
	if cl.Revision <= rev || len(cl.Warnings) != 1 {
		t.Errorf("after unset: revision %d → %d, warnings %v", rev, cl.Revision, cl.Warnings)
	}
}

// buildXLSX writes a minimal workbook with one sheet; strings go through
// sharedStrings except the ones marked inline.
func buildXLSX(t *testing.T, rows [][]any) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	var shared []string
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for r, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, r+1)
		for c, v := range row {
			ref := fmt.Sprintf("%c%d", 'A'+c, r+1)
			switch x := v.(type) {
			case string:
				if strings.HasPrefix(x, "inline:") {
					fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, strings.TrimPrefix(x, "inline:"))
					continue
				}
				shared = append(shared, x)
				fmt.Fprintf(&sheet, `<c r="%s" t="s"><v>%d</v></c>`, ref, len(shared)-1)
			case float64:
				fmt.Fprintf(&sheet, `<c r="%s"><v>%v</v></c>`, ref, x)
			case int:
				fmt.Fprintf(&sheet, `<c r="%s"><v>%d</v></c>`, ref, x)
			case nil:
				// empty cell
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	var ss strings.Builder
	ss.WriteString(`<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for _, s := range shared {
		fmt.Fprintf(&ss, `<si><t>%s</t></si>`, s)
	}
	ss.WriteString(`</sst>`)
	add("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`)
	add("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Negociação" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	add("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
	add("xl/sharedStrings.xml", ss.String())
	add("xl/worksheets/sheet1.xml", sheet.String())
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var b3Header = []any{"Data do Negócio", "Tipo de Movimentação", "Mercado", "Prazo/Vencimento", "Instituição", "Código de Negociação", "Quantidade", "Preço", "Valor"}

func TestImportB3Extract(t *testing.T) {
	e := newEnv(t)
	write := func(name string, content []byte) string {
		p := filepath.Join(e.dir, name)
		if err := os.WriteFile(p, content, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	x := buildXLSX(t, [][]any{
		b3Header,
		{45293, "Compra", "Mercado à Vista", "-", "XP INVESTIMENTOS CCTVM S/A", "PETR4", 100, 10.0, 1000.0}, // Excel serial 2024-01-02
		{"05/01/2024", "Venda", "inline:Mercado à Vista", "-", "XP INVESTIMENTOS CCTVM S/A", "PETR4", 50, 6.0, 300.0},
		{"08/01/2024", "Compra", "Mercado Fracionário", "-", "XP INVESTIMENTOS CCTVM S/A", "PETR4F", 7, 6.2, 43.4},
		{"09/01/2024", "Compra", "Opções de Compra", "19/01/2024", "XP INVESTIMENTOS CCTVM S/A", "PETRA123", 100, 0.5, 50.0},
		{nil, nil, nil},
	})
	res, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: write("negociacao-2024.xlsx", x), Format: "b3", Reason: "Área do Investidor"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "completed" || res.Format != "b3" || res.Lines != 4 || res.Created != 3 || res.Skipped != 1 || res.Duplicates != 0 ||
		!strings.Contains(res.Skipped_[0], "Opções de Compra") || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "no fees") {
		t.Fatalf("import: %+v", *res)
	}
	mv, _ := e.pf.Movements(e.ctx, portfolio.MovementsParams{})
	if len(mv.Movements) != 3 || mv.Movements[0].Source != "b3_extrato" || mv.Movements[0].TradeDate != d(2024, 1, 2) || mv.Movements[0].Account != "XP INVESTIMENTOS CCTVM S/A" ||
		mv.Movements[2].ISIN != petr || mv.Movements[2].CodNeg != "PETR4F" || mv.Movements[2].Note != "mercado fracionário" || *mv.Movements[2].Price != 620 {
		t.Fatalf("movements: %+v", mv.Movements)
	}
	r := e.positions(d(2024, 1, 8))
	if r.Positions[0].Quantity != 57 || r.Positions[0].FeesInformed || r.Positions[0].Cost != 100000-50000+4340 {
		t.Errorf("after b3: %+v", r.Positions[0])
	}
	if res2, _ := e.pf.Import(e.ctx, portfolio.ImportParams{Path: filepath.Join(e.dir, "negociacao-2024.xlsx"), Format: "b3"}); res2.Status != "noop" {
		t.Errorf("noop: %+v", *res2)
	}
	// CSV export of an overlapping period: duplicates skipped, the new line created; 'Valor' mismatch warned.
	csvText := "\ufeffData do Negócio;Tipo de Movimentação;Mercado;Prazo/Vencimento;Instituição;Código de Negociação;Quantidade;Preço;Valor\r\n" +
		"05/01/2024;Venda;Mercado à Vista;-;XP INVESTIMENTOS CCTVM S/A;PETR4;50;R$ 6,00;R$ 300,00\r\n" +
		"10/01/2024;Compra;Mercado à Vista;-;XP INVESTIMENTOS CCTVM S/A;PETR4;10;6,30;99,99\r\n"
	res3, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: write("negociacao-b.csv", []byte(csvText)), Format: "b3"})
	if err != nil {
		t.Fatal(err)
	}
	if res3.Created != 1 || res3.Duplicates != 1 || len(res3.Warnings) != 2 || !strings.Contains(res3.Warnings[0], "'Valor'") {
		t.Errorf("csv overlap: %+v", *res3)
	}
	// Rejections: unknown column, the other extract, a market-only file, unknown type.
	for name, content := range map[string][]byte{
		"column.xlsx":      buildXLSX(t, [][]any{append(append([]any{}, b3Header...), "Taxa"), {"05/01/2024", "Venda", "Mercado à Vista", "-", "XP", "PETR4", 1, 6.0, 6.0, 0.1}}),
		"movimentacao.csv": []byte("Entrada/Saída;Data;Movimentação;Produto;Instituição;Quantidade;Preço unitário;Valor da Operação\nCredito;02/01/2024;Dividendo;PETR4 - PETROBRAS PN;XP;100;0,50;50,00\n"),
		"options.xlsx":     buildXLSX(t, [][]any{b3Header, {"09/01/2024", "Compra", "Opções de Compra", "-", "XP", "PETRA123", 100, 0.5, 50.0}}),
		"type.xlsx":        buildXLSX(t, [][]any{b3Header, {"09/01/2024", "Empréstimo", "Mercado à Vista", "-", "XP", "PETR4", 100, 0.5, 50.0}}),
	} {
		_, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: write(name, content), Format: "b3"})
		if err == nil {
			t.Errorf("%s accepted", name)
		} else if name == "movimentacao.csv" && !strings.Contains(err.Error(), "Movimentação") {
			t.Errorf("movimentacao: %v", err)
		}
	}
	if _, err := e.pf.Import(e.ctx, portfolio.ImportParams{Path: "x", Format: "xlsx"}); err == nil {
		t.Error("unknown format accepted")
	}
}

func TestSalesReport(t *testing.T) {
	e := newEnv(t)
	e.add(portfolio.NewMovement{Type: "compra", TradeDate: d(2024, 1, 2), CodNeg: "PETR4", Quantity: 100, Price: 1000, Fees: 500, Account: "XP"})
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeSplit, ComDate: d(2024, 1, 3), FactorNum: 2, FactorDen: 1, Reason: "AGE"}); err != nil {
		t.Fatal(err)
	}
	e.add(portfolio.NewMovement{Type: "venda", TradeDate: d(2024, 1, 5), CodNeg: "PETR4", Quantity: 50, Price: 600, Account: "XP"})
	e.add(portfolio.NewMovement{Type: "venda", TradeDate: d(2024, 1, 10), CodNeg: "PETR4", Quantity: 10, Price: 620, Fees: 100})
	bonus, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petr, Type: events.TypeBonus, ComDate: d(2024, 1, 11), FactorNum: 101, FactorDen: 100, Reason: "AGE"})
	if err != nil {
		t.Fatal(err)
	}
	e.add(portfolio.NewMovement{Type: "venda_fracao", TradeDate: d(2024, 1, 15), CodNeg: "PETR4", EventID: bonus.ID, Value: 250})

	res, err := e.pf.Sales(e.ctx, portfolio.SalesParams{Year: 2024})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 3 || res.From != d(2024, 1, 1) || res.To != d(2024, 12, 31) {
		t.Fatalf("items: %+v", res.Items)
	}
	s1, s2, s3 := res.Items[0], res.Items[1], res.Items[2]
	// 100 @ 10 + 5 fees = 1005; split → 200 @ 5.025; sell 50: cost 251.25, net 300, result 48.75.
	if s1.Class != "acao" || s1.ClassSource != "rule" || s1.Quantity != 50 || s1.Gross != 30000 || s1.Fees != 0 || s1.Net != 30000 || s1.Cost != 25125 || s1.Result != 4875 || s1.FeesInformed || s1.Account != "XP" {
		t.Errorf("sale 1: %+v", s1)
	}
	// 150 @ 5.025 (cost 753.75); sell 10 @ 6.20 − 1.00: cost 50.25, net 61.00, result 10.75.
	if s2.Gross != 6200 || s2.Fees != 100 || s2.Net != 6100 || s2.Cost != 5025 || s2.Result != 1075 || !s2.FeesInformed {
		t.Errorf("sale 2: %+v", s2)
	}
	if s3.Type != "venda_fracao" || s3.EventID == nil || *s3.EventID != bonus.ID || s3.FractionQty != "0.4" || s3.Gross != 250 || s3.Result != 250-s3.Cost || s3.Cost <= 0 {
		t.Errorf("fraction sale: %+v", s3)
	}
	if len(res.Months) != 1 || res.Months[0].Month != "2024-01" || res.Months[0].Sales != 3 || len(res.Months[0].Classes) != 1 || res.Months[0].Classes[0].Class != "acao" ||
		res.Months[0].Gross != 36450 || res.Months[0].Result != 4875+1075+s3.Result || res.TotalResult != res.Months[0].Result || res.TotalFees != 100 {
		t.Errorf("months: %+v totals result=%v fees=%v", res.Months, res.TotalResult, res.TotalFees)
	}
	if len(res.ByClass) != 1 || res.ByClass[0].Sales != 3 || len(res.Classes) != 1 || res.Classes[0].Class != "acao" {
		t.Errorf("by class: %+v classes %+v", res.ByClass, res.Classes)
	}
	// The realized result equals what positions report.
	if p := e.positions(d(2024, 1, 16)); p.TotalRealized != res.TotalResult {
		t.Errorf("realized: positions %v vs sales %v", p.TotalRealized, res.TotalResult)
	}
	// Windows and errors.
	if r, _ := e.pf.Sales(e.ctx, portfolio.SalesParams{From: d(2024, 1, 6), To: d(2024, 1, 12)}); len(r.Items) != 1 || r.Items[0].Quantity != 10 {
		t.Errorf("window: %+v", r.Items)
	}
	if r, _ := e.pf.Sales(e.ctx, portfolio.SalesParams{Year: 2023}); len(r.Items) != 0 || len(r.Months) != 0 {
		t.Errorf("empty year: %+v", r)
	}
	if _, err := e.pf.Sales(e.ctx, portfolio.SalesParams{Year: 2024, From: d(2024, 1, 1)}); err == nil {
		t.Error("year + from accepted")
	}
	if _, err := e.pf.Sales(e.ctx, portfolio.SalesParams{Portfolio: "nope"}); err == nil {
		t.Error("unknown portfolio accepted")
	}
	// An override changes the class in the report and is marked as such.
	if _, err := e.pf.SetClass(e.ctx, "PETR4", "unit", "teste"); err != nil {
		t.Fatal(err)
	}
	res, _ = e.pf.Sales(e.ctx, portfolio.SalesParams{Year: 2024})
	if res.Items[0].Class != "unit" || res.Items[0].ClassSource != "override" || res.Months[0].Classes[0].Class != "unit" {
		t.Errorf("override in sales: %+v", res.Items[0])
	}
	_ = dec.Cents(0)
}
