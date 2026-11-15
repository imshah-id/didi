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

// firstGeneration rewrites the default report as the first forms printed it:
// US timestamps in the header and the given text in the payment cell.
func firstGeneration(approval, com, sent, payment string) []pdftext.Word {
	var out []pdftext.Word
	for _, w := range proventostest.Words(proventostest.Default()) {
		switch {
		case w.Text == "23/04/2026" && w.X > 300: // sent date
			w.Text = sent
			out = append(out, w, shift(w, 47, "6:23:22"), shift(w, 85, "PM"))
		case w.Text == "23/04/2026" && w.X < 100: // approval
			w.Text = approval
			out = append(out, w, shift(w, 47, "12:00:00"), shift(w, 89, "AM"))
		case w.Text == "24/04/2026": // data-com
			w.Text = com
			out = append(out, w, shift(w, 47, "12:00:00"), shift(w, 89, "AM"))
		case w.Text == "08/05/2026": // payment cell, never with a time
			w.Text = payment
			out = append(out, w)
		default:
			out = append(out, w)
		}
	}
	return out
}

// The first forms (sent until 03/11/2022) print the payment date as
// MM/DD/YYYY without a time; from 04/11/2022 the cell is dd/mm/yyyy although
// the header keeps its US timestamps; "01/01/0001" is .NET's empty date
// (PRD-F6 §14, measured on the real base).
func TestFirstGenerationPaymentDate(t *testing.T) {
	for _, c := range []struct {
		name                         string
		approval, com, sent, payment string
		want                         civil.Date
		problem                      string
	}{
		{"US order, unambiguous", "10/31/2022", "11/10/2022", "10/31/2022", "11/24/2022", civil.Of(2022, 11, 24), ""},
		{"US order, day and month both ≤ 12", "9/30/2022", "10/31/2022", "10/20/2022", "11/10/2022", civil.Of(2022, 11, 10), ""},
		{"last US day", "11/3/2022", "11/10/2022", "11/3/2022", "12/20/2022", civil.Of(2022, 12, 20), ""},
		{"after the cut-over the cell is dd/mm", "11/7/2022", "11/21/2022", "11/8/2022", "01/12/2022", civil.Of(2022, 12, 1), ""},
		{"cut-over day, only the US reading is after the data-com", "11/3/2022", "11/10/2022", "11/4/2022", "12/01/2022", civil.Of(2022, 12, 1), ""},
		{"cut-over day, only dd/mm is a date", "11/3/2022", "11/10/2022", "11/4/2022", "25/11/2022", civil.Of(2022, 11, 25), ""},
		{"cut-over day, both readings fit: do not guess", "11/3/2022", "11/10/2022", "11/4/2022", "11/12/2022", civil.Date{}, "cannot be told apart"},
		{"empty .NET date means no payment date yet", "12/1/2022", "12/12/2022", "12/1/2022", "01/01/0001", civil.Date{}, ""},
	} {
		rep, err := proventos.Parse(firstGeneration(c.approval, c.com, c.sent, c.payment))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		problems := strings.Join(rep.Problems, "; ")
		if c.problem == "" && problems != "" {
			t.Errorf("%s: problems: %s", c.name, problems)
			continue
		}
		if c.problem != "" && !strings.Contains(problems, c.problem) {
			t.Errorf("%s: want a problem with %q, got %q", c.name, c.problem, problems)
			continue
		}
		if got := rep.Lines[0].PaymentDate; got != c.want {
			t.Errorf("%s: payment date %s, want %s", c.name, got, c.want)
		}
	}
}
