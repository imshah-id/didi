package proventos_test

import (
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/pdftext"
	"github.com/phbpx/didi/internal/proventos"
	"github.com/phbpx/didi/internal/proventos/proventostest"
	"github.com/phbpx/didi/internal/types/civil"
)

// Forms generated until early 2023 printed .NET US-culture timestamps
// ("2/15/2023 12:00:00 AM") in every date field, split into three words;
// and values of R$ 1,000+ come without thousands separators.
func TestLegacyUSDatesAndPlainThousands(t *testing.T) {
	ws := proventostest.Words(proventostest.Default())
	var out []pdftext.Word
	for _, w := range ws {
		switch w.Text {
		case "23/04/2026": // approval + sent date + linked doc date
			if w.X > 300 { // sent date column
				out = append(out, w, shift(w, 47, "6:30:12"), shift(w, 85, "PM"))
			} else {
				out = append(out, w, shift(w, 47, "12:00:00"), shift(w, 89, "AM"))
			}
			w2 := out[len(out)-3]
			w2.Text = "4/23/2026"
			out[len(out)-3] = w2
		case "24/04/2026":
			w.Text = "4/24/2026"
			out = append(out, w, shift(w, 47, "12:00:00"), shift(w, 89, "AM"))
		case "08/05/2026":
			w.Text = "5/8/2026"
			out = append(out, w, shift(w, 40, "12:00:00"), shift(w, 82, "AM"))
		case "0,0813001921": // -> 1412,877 wrapped as 1412,87700000 + 000
			w.Text = "1412,87700000"
			out = append(out, w)
		case "0":
			if w.X == 124.9 {
				w.Text = "000"
			}
			out = append(out, w)
		default:
			out = append(out, w)
		}
	}
	rep, err := proventos.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Problems) != 0 {
		t.Fatalf("problems: %v", rep.Problems)
	}
	if rep.ApprovalDate != civil.Of(2026, 4, 23) || rep.LastDateWith != civil.Of(2026, 4, 24) || rep.SentDate != civil.Of(2026, 4, 23) {
		t.Errorf("dates: approval=%s com=%s sent=%s", rep.ApprovalDate, rep.LastDateWith, rep.SentDate)
	}
	if len(rep.Lines) != 1 || rep.Lines[0].PaymentDate != civil.Of(2026, 5, 8) || rep.Lines[0].GrossValue != 141287700000000 {
		t.Errorf("line: %+v", rep.Lines)
	}
	// Day > 12 in US order must still parse (unambiguous).
	if d, err := parseVia("12/13/2026 12:00:00 AM"); err != nil || d != civil.Of(2026, 12, 13) {
		t.Errorf("12/13/2026: %s %v", d, err)
	}
	// Without a time component the order stays dd/mm.
	if d, err := parseVia("05/08/2026"); err != nil || d != civil.Of(2026, 8, 5) {
		t.Errorf("05/08/2026: %s %v", d, err)
	}
}

func shift(w pdftext.Word, dx float64, text string) pdftext.Word {
	w.X += dx
	w.Text = text
	return w
}

// parseVia runs a date through the real parser by planting it as the
// payment date of a minimal report.
func parseVia(date string) (civil.Date, error) {
	spec := proventostest.Default()
	spec.Lines[0].PaymentDate = civil.Date{}
	ws := proventostest.Words(spec)
	for i, tok := range strings.Fields(date) {
		ws = append(ws, pdftext.Word{Page: 1, X: 460.5 + 40*float64(i), Y: 842 - 295.9, Size: 8, Text: tok})
	}
	rep, err := proventos.Parse(ws)
	if err != nil {
		return civil.Date{}, err
	}
	if len(rep.Problems) > 0 {
		return civil.Date{}, errorsJoin(rep.Problems)
	}
	return rep.Lines[0].PaymentDate, nil
}

type joinedErr string

func (e joinedErr) Error() string { return string(e) }

func errorsJoin(ps []string) error { return joinedErr(strings.Join(ps, "; ")) }
