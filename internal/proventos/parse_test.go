package proventos_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/pdftext"
	"github.com/phbpx/didi/internal/proventos"
	"github.com/phbpx/didi/internal/types/civil"
)

// w places a word at form coordinates (x from the left, y from the top of an
// A4 page, as PyMuPDF reports them) and converts to PDF coordinates.
func w(x, top float64, text string) pdftext.Word {
	return pdftext.Word{Page: 1, X: x, X1: x + 5*float64(len(text)), Y: 842 - top, Size: 8, Text: text}
}

// header reproduces the fixed part of report 1508139-v1 (Magazine Luiza,
// 2026-04-23) as extracted from the real PDF, up to the table header.
func header() []pdftext.Word {
	return []pdftext.Word{
		w(58.7, 60.5, "Provento"),
		w(58.7, 91.0, "Denominação"), w(127.1, 91.0, "Social"), w(245.9, 88.0, "Protocolo"), w(295.4, 88.0, "IPE"),
		w(58.7, 105.0, "MAGAZINE"), w(113.7, 105.0, "LUIZA"), w(144.8, 105.0, "S.A."),
		w(245.9, 105.0, "23/04/2026"), w(301.5, 105.0, "022470IPE230420260161733217-89"), w(471.1, 105.0, "Aviso"), w(498.3, 105.0, "aos"),
		w(245.9, 116.1, "Acionistas"), w(297.0, 116.1, "Outros"), w(329.8, 116.1, "avisos"),
		w(58.7, 134.3, "Ato"), w(78.1, 134.3, "Societário"), w(245.9, 131.4, "Outros"),
		w(58.7, 148.3, "AGO/E"),
		w(58.7, 168.3, "Data"), w(83.2, 168.3, "Aprovação"), w(245.9, 168.3, "Ultimo"), w(279.8, 168.3, "dia"), w(297.0, 168.3, "de"), w(311.5, 168.3, "negociação"), w(369.3, 168.3, "com"), w(392.6, 168.3, "Direitos"),
		w(58.7, 182.3, "23/04/2026"), w(245.9, 182.3, "24/04/2026"),
		w(58.7, 199.4, "Protocolo"), w(108.2, 199.4, "Provento"), w(245.9, 202.4, "Versão"), w(339.5, 199.4, "Data"), w(364.0, 199.4, "Envio"),
		w(58.7, 216.4, "1508003"), w(245.9, 216.4, "1"), w(339.5, 216.4, "23/04/2026"),
		w(58.7, 263.8, "Código"), w(95.9, 263.8, "ISIN"), w(124.9, 260.8, "Valor"), w(152.7, 260.8, "Bruto"), w(124.9, 272.0, "(R$/Unidade)"),
		w(195.7, 263.8, "Período"), w(195.7, 272.0, "Base"), w(261.8, 263.8, "Execício"), w(261.8, 272.0, "Social"),
		w(328.1, 263.8, "Haverá"), w(328.1, 274.9, "Atualização"), w(394.2, 260.8, "Forma"), w(427.6, 260.8, "de"), w(394.2, 272.0, "Pagamento"),
		w(460.5, 260.8, "Data"), w(460.5, 272.0, "Pagamento"),
	}
}

func parcelamentoHeader(top float64) []pdftext.Word {
	return []pdftext.Word{
		w(58.7, top, "Parcelamento"),
		w(58.7, top+27, "Dia"), w(77.0, top+27, "de"), w(91.5, top+27, "Pagamento"), w(148.2, top+27, "das"), w(168.2, top+27, "Parcelas"),
		w(292.7, top+27, "Valor"), w(320.5, top+27, "Bruto"), w(349.9, top+27, "(R$/Unidade)"),
	}
}

func mgluWords() []pdftext.Word {
	ws := header()
	ws = append(ws,
		w(58.7, 295.9, "BRMGLUAC"), w(58.7, 307.0, "NOR2"), w(124.9, 295.9, "0,0813001921"), w(124.9, 307.0, "0"),
		w(195.7, 295.9, "Anual"), w(261.8, 295.9, "2025"), w(328.1, 298.8, "Não"), w(394.2, 295.9, "A"), w(403.7, 295.9, "Vista"), w(460.5, 295.9, "08/05/2026"),
	)
	return append(ws, parcelamentoHeader(357.6)...)
}

func TestParseEquityReport(t *testing.T) {
	rep, err := proventos.Parse(mgluWords())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Problems) != 0 {
		t.Fatalf("problems: %v", rep.Problems)
	}
	if rep.Company != "MAGAZINE LUIZA S.A." || rep.Protocol != "1508003" || rep.Version != 1 {
		t.Errorf("header: %+v", *rep)
	}
	if rep.ApprovalDate != civil.Of(2026, 4, 23) || rep.LastDateWith != civil.Of(2026, 4, 24) || rep.SentDate != civil.Of(2026, 4, 23) {
		t.Errorf("dates: %s %s %s", rep.ApprovalDate, rep.LastDateWith, rep.SentDate)
	}
	if rep.LinkedDocDate != civil.Of(2026, 4, 23) || rep.LinkedDocCode != "022470IPE230420260161733217-89" || !strings.Contains(rep.LinkedDocText, "Aviso aos Acionistas") {
		t.Errorf("linked doc: %s %s %q", rep.LinkedDocDate, rep.LinkedDocCode, rep.LinkedDocText)
	}
	if rep.CorporateAct != "AGO/E" {
		t.Errorf("act = %q", rep.CorporateAct)
	}
	if len(rep.Lines) != 1 {
		t.Fatalf("lines = %d", len(rep.Lines))
	}
	ln := rep.Lines[0]
	if ln.ISIN != "BRMGLUACNOR2" || ln.GrossText != "0,08130019210" || ln.GrossValue != 8130019210 || proventos.FormatValue(ln.GrossValue) != "0.08130019210" {
		t.Errorf("line: %+v (%s)", ln, proventos.FormatValue(ln.GrossValue))
	}
	if ln.BasePeriod != "Anual" || ln.FiscalYear != "2025" || ln.Updated != "Não" || ln.PaymentForm != "A Vista" || ln.PaymentDate != civil.Of(2026, 5, 8) {
		t.Errorf("line fields: %+v", ln)
	}
	if len(rep.Installments) != 0 {
		t.Errorf("installments: %+v", rep.Installments)
	}
}

// Mirrors real reports 1470419-v2 (two ISINs), 1469226-v2 (Parcelado with a
// dateless installment) and a wrapped ISIN whose fragment starts with "BR".
func TestParseMultiRowParceladoAndWrappedISIN(t *testing.T) {
	ws := header()
	ws = append(ws,
		w(58.7, 295.9, "BRITUBACN"), w(58.7, 307.0, "OR4"), w(124.9, 295.9, "0,0181820000"), w(124.9, 307.0, "0"),
		w(195.7, 295.9, "Mensal"), w(261.8, 295.9, "2026"), w(328.1, 298.8, "Não"), w(394.2, 295.9, "A"), w(403.7, 295.9, "Vista"), w(460.5, 295.9, "04/01/2027"),
		w(58.7, 322.1, "BR"), w(58.7, 333.3, "BRSRACNOR6"), w(124.9, 322.1, "1.234,5678900"), w(124.9, 333.3, "00"),
		w(195.7, 325.0, "3º"), w(207.6, 325.0, "Trimestre"), w(261.8, 322.1, "2026"), w(328.1, 325.1, "Sim"), w(394.2, 322.1, "Parcelado"),
	)
	ws = append(ws, parcelamentoHeader(383.9)...)
	ws = append(ws,
		w(292.7, 427.7, "0.16603820000"),
		w(58.7, 444.8, "02/02/2027"), w(292.7, 444.8, "0.24629500000"),
	)
	rep, err := proventos.Parse(ws)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Problems) != 0 {
		t.Fatalf("problems: %v", rep.Problems)
	}
	if len(rep.Lines) != 2 {
		t.Fatalf("lines = %d: %+v", len(rep.Lines), rep.Lines)
	}
	if rep.Lines[0].ISIN != "BRITUBACNOR4" || rep.Lines[0].GrossValue != 1818200000 {
		t.Errorf("row 0: %+v", rep.Lines[0])
	}
	r1 := rep.Lines[1]
	if r1.ISIN != "BRBRSRACNOR6" || r1.GrossValue != 123456789000000 || r1.BasePeriod != "3º Trimestre" || r1.Updated != "Sim" || r1.PaymentForm != "Parcelado" || !r1.PaymentDate.IsZero() {
		t.Errorf("row 1: %+v", r1)
	}
	if len(rep.Installments) != 2 || !rep.Installments[0].PaymentDate.IsZero() || rep.Installments[0].GrossValue != 16603820000 ||
		rep.Installments[1].PaymentDate != civil.Of(2027, 2, 2) || rep.Installments[1].GrossValue != 24629500000 {
		t.Errorf("installments: %+v", rep.Installments)
	}
}

func TestProblemsNotGuesses(t *testing.T) {
	ws := mgluWords()
	for i := range ws {
		if ws[i].Text == "08/05/2026" {
			ws[i].Text = "01/01/2026" // payment before data-com
		}
		if ws[i].Text == "0" && ws[i].X == 124.9 {
			ws[i].Text = "05" // 12 decimals, last one significant
		}
	}
	rep, err := proventos.Parse(ws)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(rep.Problems, "; ")
	if !strings.Contains(joined, "pagamento") || !strings.Contains(joined, "decimals") {
		t.Errorf("problems: %s", joined)
	}

	// A blank payment date is legitimate (date not fixed yet): no problem,
	// date left unset.
	ws = mgluWords()
	var noDate []pdftext.Word
	for _, x := range ws {
		if x.Text != "08/05/2026" {
			noDate = append(noDate, x)
		}
	}
	rep, _ = proventos.Parse(noDate)
	if len(rep.Problems) != 0 || !rep.Lines[0].PaymentDate.IsZero() {
		t.Errorf("blank payment date: problems=%v date=%s", rep.Problems, rep.Lines[0].PaymentDate)
	}

	// "Parcelado" without an installments table is a problem.
	ws = mgluWords()
	for i := range ws {
		if ws[i].Text == "08/05/2026" {
			ws[i].Text = ""
		}
		if ws[i].Text == "A" && ws[i].X == 394.2 {
			ws[i].Text = "Parcelado"
		}
		if ws[i].Text == "Vista" {
			ws[i].Text = ""
		}
	}
	var parc []pdftext.Word
	for _, x := range ws {
		if x.Text != "" {
			parc = append(parc, x)
		}
	}
	rep, _ = proventos.Parse(parc)
	if !strings.Contains(strings.Join(rep.Problems, ";"), "sem tabela de parcelas") {
		t.Errorf("parcelado without installments not flagged: %v", rep.Problems)
	}

	// Truncated document: no Parcelamento section.
	var cut []pdftext.Word
	for _, x := range mgluWords() {
		if x.Y > 842-350 {
			cut = append(cut, x)
		}
	}
	rep, err = proventos.Parse(cut)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(rep.Problems, ";"), "Parcelamento") {
		t.Errorf("truncation not flagged: %v", rep.Problems)
	}

	// Not a proventos form at all.
	if _, err := proventos.Parse([]pdftext.Word{w(10, 10, "Hello")}); err == nil {
		t.Error("random text accepted")
	}
}

// TestRealSamples is the parser proof over real CVM PDFs (PRD-F6 §10): set
// DIDI_PDF_DIR to a directory of Relatório de Proventos PDFs.
func TestRealSamples(t *testing.T) {
	dir := os.Getenv("DIDI_PDF_DIR")
	if dir == "" {
		t.Skip("DIDI_PDF_DIR not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.pdf"))
	if len(files) == 0 {
		t.Skip("no PDFs")
	}
	okN, pending := 0, 0
	reasons := map[string]int{}
	lines, isins, installments := 0, map[string]bool{}, 0
	var sample []string
	for _, f := range files {
		res, err := pdftext.ExtractFile(f)
		if err != nil {
			pending++
			reasons["pdf: "+err.Error()]++
			continue
		}
		rep, err := proventos.Parse(res.Words)
		if err != nil {
			pending++
			reasons[err.Error()]++
			t.Logf("PENDING %s: %v", filepath.Base(f), err)
			continue
		}
		if len(rep.Problems) > 0 {
			pending++
			for _, p := range rep.Problems {
				key := p
				if i := strings.Index(p, ":"); i > 0 {
					key = p[:i]
				}
				reasons[key]++
			}
			t.Logf("PENDING %s: %v", filepath.Base(f), rep.Problems)
			continue
		}
		okN++
		lines += len(rep.Lines)
		installments += len(rep.Installments)
		for _, ln := range rep.Lines {
			isins[ln.ISIN] = true
		}
		if len(sample) < 3 {
			b, _ := json.Marshal(rep)
			sample = append(sample, string(b))
		}
	}
	t.Logf("files=%d ok=%d pending=%d lines=%d distinct ISIN=%d installments=%d", len(files), okN, pending, lines, len(isins), installments)
	var keys []string
	for k := range reasons {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("  reason x%d: %s", reasons[k], k)
	}
	for _, s := range sample {
		t.Log(s)
	}
	if okN*100 < len(files)*95 {
		t.Errorf("extraction rate %.0f%% below the 95%% target", float64(okN)*100/float64(len(files)))
	}
}
