package proventos_test

import (
	"testing"

	"github.com/phbpx/didi/internal/pdftext"
	"github.com/phbpx/didi/internal/proventos"
	"github.com/phbpx/didi/internal/proventos/proventostest"
	"github.com/phbpx/didi/internal/types/civil"
)

// A real PDF (Form XObject, NUL padding) built from a spec must survive
// bytes -> words -> Report unchanged.
func TestRoundTripThroughPDF(t *testing.T) {
	spec := proventostest.Default()
	spec.Lines = append(spec.Lines, proventostest.LineSpec{
		ISIN: "BRMGLUACNPR9", Value: "1.234,56789012345", BasePeriod: "1º Trimestre", FiscalYear: "2026", Updated: "Sim", PaymentForm: "Parcelado",
	})
	spec.Installments = []proventostest.InstallmentSpec{{Value: "0.50000000000"}, {Date: civil.Of(2026, 7, 10), Value: "734.56789012345"}}

	res, err := pdftext.Extract(proventostest.PDF(spec))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings: %v", res.Warnings)
	}
	rep, err := proventos.Parse(res.Words)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Problems) != 0 {
		t.Fatalf("problems: %v", rep.Problems)
	}
	if rep.Company != "MAGAZINE LUIZA S.A." || rep.Protocol != "1508003" || rep.LastDateWith != civil.Of(2026, 4, 24) {
		t.Errorf("header: %+v", *rep)
	}
	if len(rep.Lines) != 2 || rep.Lines[0].ISIN != "BRMGLUACNOR2" || rep.Lines[0].GrossValue != 8130019210 {
		t.Fatalf("lines: %+v", rep.Lines)
	}
	if rep.Lines[1].ISIN != "BRMGLUACNPR9" || rep.Lines[1].GrossValue != 123456789012345 || rep.Lines[1].BasePeriod != "1º Trimestre" || !rep.Lines[1].PaymentDate.IsZero() {
		t.Errorf("line 1: %+v", rep.Lines[1])
	}
	if len(rep.Installments) != 2 || rep.Installments[0].GrossValue != 50000000000 || rep.Installments[1].GrossValue != 73456789012345 {
		t.Errorf("installments: %+v", rep.Installments)
	}
}
