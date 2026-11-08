// Package proventostest builds word layouts (and, with pdftexttest, real
// PDF bytes) of the CVM Formulário de Proventos for tests. Coordinates were
// taken from real 2026 reports.
package proventostest

import (
	"fmt"

	"github.com/phbpx/didi/internal/pdftext"
	"github.com/phbpx/didi/internal/pdftext/pdftexttest"
	"github.com/phbpx/didi/internal/types/civil"
)

// Spec describes a synthetic report.
type Spec struct {
	Company       string
	LinkedDocDate civil.Date
	LinkedDocCode string
	LinkedDocText string // e.g. "Aviso aos Acionistas Outros avisos"
	CorporateAct  string
	ApprovalDate  civil.Date
	ComDate       civil.Date
	Protocol      string
	Version       int
	SentDate      civil.Date
	Lines         []LineSpec
	Installments  []InstallmentSpec
}

// LineSpec is one ISIN row.
type LineSpec struct {
	ISIN        string
	Value       string // as printed, e.g. "0,08130019210"
	BasePeriod  string
	FiscalYear  string
	Updated     string
	PaymentForm string
	PaymentDate civil.Date // zero = blank
}

// InstallmentSpec is one row of the Parcelamento table.
type InstallmentSpec struct {
	Date  civil.Date // zero = blank
	Value string     // dot decimal, e.g. "0.16603820000"
}

// Default returns a plausible single-line equity report (modelled on
// MAGAZINE LUIZA, protocol 1508003, 2026-04-23).
func Default() Spec {
	return Spec{
		Company: "MAGAZINE LUIZA S.A.", LinkedDocDate: civil.Of(2026, 4, 23), LinkedDocCode: "022470IPE230420260161733217-89",
		LinkedDocText: "Aviso aos Acionistas Outros avisos", CorporateAct: "AGO/E",
		ApprovalDate: civil.Of(2026, 4, 23), ComDate: civil.Of(2026, 4, 24),
		Protocol: "1508003", Version: 1, SentDate: civil.Of(2026, 4, 23),
		Lines: []LineSpec{{ISIN: "BRMGLUACNOR2", Value: "0,08130019210", BasePeriod: "Anual", FiscalYear: "2025", Updated: "Não", PaymentForm: "A Vista", PaymentDate: civil.Of(2026, 5, 8)}},
	}
}

func br(d civil.Date) string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%02d/%02d/%04d", d.Day, int(d.Month), d.Year)
}

// w places a word at form coordinates (x from the left, y from the top).
func w(x, top float64, text string) pdftext.Word {
	return pdftext.Word{Page: 1, X: x, X1: x + 4.5*float64(len(text)), Y: 842 - top, Size: 8, Text: text}
}

// Words renders the spec as positioned words.
func Words(s Spec) []pdftext.Word {
	ws := []pdftext.Word{
		w(58.7, 60.5, "Provento"),
		w(58.7, 91.0, "Denominação"), w(127.1, 91.0, "Social"), w(245.9, 88.0, "Protocolo"), w(295.4, 88.0, "IPE"),
		w(58.7, 105.0, s.Company),
		w(245.9, 105.0, br(s.LinkedDocDate)), w(301.5, 105.0, s.LinkedDocCode),
		w(245.9, 116.1, s.LinkedDocText),
		w(58.7, 134.3, "Ato"), w(78.1, 134.3, "Societário"), w(245.9, 131.4, "Outros"),
		w(58.7, 148.3, s.CorporateAct),
		w(58.7, 168.3, "Data"), w(83.2, 168.3, "Aprovação"), w(245.9, 168.3, "Ultimo"), w(279.8, 168.3, "dia"), w(297.0, 168.3, "de"), w(311.5, 168.3, "negociação"), w(369.3, 168.3, "com"), w(392.6, 168.3, "Direitos"),
		w(58.7, 182.3, br(s.ApprovalDate)), w(245.9, 182.3, br(s.ComDate)),
		w(58.7, 199.4, "Protocolo"), w(108.2, 199.4, "Provento"), w(245.9, 202.4, "Versão"), w(339.5, 199.4, "Data"), w(364.0, 199.4, "Envio"),
		w(58.7, 216.4, s.Protocol), w(245.9, 216.4, fmt.Sprint(s.Version)), w(339.5, 216.4, br(s.SentDate)),
		w(58.7, 263.8, "Código"), w(95.9, 263.8, "ISIN"), w(124.9, 260.8, "Valor"), w(152.7, 260.8, "Bruto"), w(124.9, 272.0, "(R$/Unidade)"),
		w(195.7, 263.8, "Período"), w(195.7, 272.0, "Base"), w(261.8, 263.8, "Execício"), w(261.8, 272.0, "Social"),
		w(328.1, 263.8, "Haverá"), w(328.1, 274.9, "Atualização"), w(394.2, 260.8, "Forma"), w(427.6, 260.8, "de"), w(394.2, 272.0, "Pagamento"),
		w(460.5, 260.8, "Data"), w(460.5, 272.0, "Pagamento"),
	}
	top := 295.9
	for _, ln := range s.Lines {
		// Wrap ISIN and value like the real form does (9 + 3, 12 + rest).
		isinA, isinB := ln.ISIN, ""
		if len(ln.ISIN) > 9 {
			isinA, isinB = ln.ISIN[:9], ln.ISIN[9:]
		}
		valA, valB := ln.Value, ""
		if len(ln.Value) > 12 {
			valA, valB = ln.Value[:12], ln.Value[12:]
		}
		ws = append(ws,
			w(58.7, top, isinA), w(124.9, top, valA),
			w(195.7, top, ln.BasePeriod), w(261.8, top, ln.FiscalYear), w(328.1, top+2.9, ln.Updated), w(394.2, top, ln.PaymentForm),
		)
		if isinB != "" {
			ws = append(ws, w(58.7, top+11.1, isinB))
		}
		if valB != "" {
			ws = append(ws, w(124.9, top+11.1, valB))
		}
		if !ln.PaymentDate.IsZero() {
			ws = append(ws, w(460.5, top, br(ln.PaymentDate)))
		}
		top += 26.2
	}
	top += 35
	ws = append(ws,
		w(58.7, top, "Parcelamento"),
		w(58.7, top+27, "Dia"), w(77.0, top+27, "de"), w(91.5, top+27, "Pagamento"), w(148.2, top+27, "das"), w(168.2, top+27, "Parcelas"),
		w(292.7, top+27, "Valor"), w(320.5, top+27, "Bruto"), w(349.9, top+27, "(R$/Unidade)"),
	)
	top += 44
	for _, ins := range s.Installments {
		if !ins.Date.IsZero() {
			ws = append(ws, w(58.7, top, br(ins.Date)))
		}
		ws = append(ws, w(292.7, top, ins.Value))
		top += 17
	}
	var out []pdftext.Word
	for _, x := range ws {
		if x.Text != "" {
			out = append(out, x)
		}
	}
	return out
}

// PDF renders the spec as real PDF bytes.
func PDF(s Spec) []byte { return pdftexttest.Build(Words(s)) }
