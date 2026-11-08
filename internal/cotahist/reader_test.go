package cotahist_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Real line captured from COTAHIST_D02032026 (PETR4, 2026-03-02).
const petr4Line = "012026030202PETR4       010PETROBRAS   PN  ATZ N2   R$  000000000413000000000041530000000004052000000000409700000000041130000000004112000000000411489881000000000083817000000000343424328200000000000000009999123100000010000000000000BRPETRACNPR6224"

func readAll(t *testing.T, data []byte) (*cotahist.Header, []*cotahist.Quote, *cotahist.Trailer, error) {
	t.Helper()
	r := cotahist.NewReader(bytes.NewReader(data))
	h, err := r.Header()
	if err != nil {
		return nil, nil, nil, err
	}
	var qs []*cotahist.Quote
	for {
		q, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return h, qs, nil, err
		}
		qs = append(qs, q)
	}
	return h, qs, r.Trailer(), nil
}

func TestParsesRealRecord(t *testing.T) {
	hdr := "00COTAHIST.2026BOVESPA 20260302" + strings.Repeat(" ", 214)
	trl := "99COTAHIST.2026BOVESPA 2026030200000000003" + strings.Repeat(" ", 203)
	data := []byte(hdr + "\r\n" + petr4Line + "\r\n" + trl + "\r\n")

	h, qs, tr, err := readAll(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if h.ArchiveName != "COTAHIST.2026" || h.Origin != "BOVESPA" || h.GeneratedOn != civil.Of(2026, 3, 2) {
		t.Errorf("header = %+v", *h)
	}
	if tr.TotalRecords != 3 {
		t.Errorf("trailer total = %d", tr.TotalRecords)
	}
	if len(qs) != 1 {
		t.Fatalf("got %d quotes", len(qs))
	}
	q := qs[0]
	want := cotahist.Quote{
		Line: 2, TradeDate: civil.Of(2026, 3, 2), CodBDI: "02", CodNeg: "PETR4", TpMerc: "010",
		NomRes: "PETROBRAS", Especi: "PN  ATZ N2", PrazoT: "", ModRef: "R$",
		PreAbe: 4130, PreMax: 4153, PreMin: 4052, PreMed: 4097, PreUlt: 4113, PreOfc: 4112, PreOfv: 4114,
		TotNeg: 89881, QuaTot: 83817000, VolTot: 343424328200,
		PreExe: 0, IndOpc: "0", DatVen: civil.Of(9999, 12, 31), FatCot: 1, PtoExe: 0,
		CodIsi: "BRPETRACNPR6", DisMes: "224",
	}
	if *q != want {
		t.Errorf("quote mismatch\n got %+v\nwant %+v", *q, want)
	}
	if q.PreUlt.String() != "41.13" || q.VolTot.String() != "3434243282.00" {
		t.Errorf("formatting: close=%s vol=%s", q.PreUlt, q.VolTot)
	}
}

func TestBuilderRoundTrip(t *testing.T) {
	in := []cotahist.Quote{
		cotahisttest.Cash("ABCD3", civil.Of(2024, 1, 2), 1000),
		cotahisttest.Cash("ABCD3", civil.Of(2024, 1, 3), 1010),
	}
	in[1].FatCot = 1000
	data := cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), in)

	_, qs, tr, err := readAll(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if tr.TotalRecords != 4 || len(qs) != 2 {
		t.Fatalf("total=%d quotes=%d", tr.TotalRecords, len(qs))
	}
	for i := range in {
		got := *qs[i]
		want := in[i]
		want.Line = i + 2
		want.DatVen = civil.Of(9999, 12, 31)
		want.IndOpc = "0"
		if got != want {
			t.Errorf("quote %d\n got %+v\nwant %+v", i, got, want)
		}
	}
}

func TestRejectsBadFiles(t *testing.T) {
	good := cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), []cotahist.Quote{
		cotahisttest.Cash("ABCD3", civil.Of(2024, 1, 2), 1000),
	})
	lines := bytes.Split(bytes.TrimRight(good, "\r\n"), []byte("\r\n"))

	cases := map[string]func() []byte{
		"empty": func() []byte { return nil },
		"no header": func() []byte {
			return bytes.Join(lines[1:], []byte("\r\n"))
		},
		"no trailer": func() []byte {
			return bytes.Join(lines[:2], []byte("\r\n"))
		},
		"wrong total": func() []byte {
			bad := bytes.Replace(lines[2], []byte("00000000003"), []byte("00000000009"), 1)
			return bytes.Join([][]byte{lines[0], lines[1], bad}, []byte("\r\n"))
		},
		"short line": func() []byte {
			return bytes.Join([][]byte{lines[0], lines[1][:200], lines[2]}, []byte("\r\n"))
		},
		"non-digit price": func() []byte {
			bad := append([]byte(nil), lines[1]...)
			bad[60] = 'X'
			return bytes.Join([][]byte{lines[0], bad, lines[2]}, []byte("\r\n"))
		},
		"record after trailer": func() []byte {
			return bytes.Join([][]byte{lines[0], lines[1], lines[2], lines[1]}, []byte("\r\n"))
		},
		"unknown record type": func() []byte {
			bad := append([]byte(nil), lines[1]...)
			bad[0], bad[1] = '7', '7'
			return bytes.Join([][]byte{lines[0], bad, lines[2]}, []byte("\r\n"))
		},
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			_, _, _, err := readAll(t, mk())
			if err == nil {
				t.Fatal("expected error")
			}
			t.Log(err)
		})
	}
}

func TestFieldErrorCarriesLine(t *testing.T) {
	good := cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), []cotahist.Quote{
		cotahisttest.Cash("ABCD3", civil.Of(2024, 1, 2), 1000),
		cotahisttest.Cash("ABCD3", civil.Of(2024, 1, 3), 1000),
	})
	// Corrupt the date of the second quote (line 3).
	off := 245 + 2 + 2 // header + CRLF + "01"
	off += 245 + 2
	good[off] = 'Z'
	_, _, _, err := readAll(t, good)
	var fe *cotahist.FieldError
	if !errors.As(err, &fe) {
		t.Fatalf("want FieldError, got %T %v", err, err)
	}
	if fe.Line != 3 || fe.Field != "DATA" {
		t.Errorf("got line=%d field=%s", fe.Line, fe.Field)
	}
}

func TestLatin1Names(t *testing.T) {
	q := cotahisttest.Cash("ABCD3", civil.Of(2024, 1, 2), 1000)
	line := []byte(cotahisttest.Line(q))
	// Put an ISO-8859-1 'Ç' (0xC7) into NOMRES (position 28).
	line[27] = 0xC7
	data := bytes.Join([][]byte{
		[]byte("00COTAHIST.2024BOVESPA 20241231" + strings.Repeat(" ", 214)),
		line,
		[]byte("99COTAHIST.2024BOVESPA 2024123100000000003" + strings.Repeat(" ", 203)),
	}, []byte("\r\n"))
	_, qs, _, err := readAll(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(qs[0].NomRes, "Ç") {
		t.Errorf("NomRes = %q", qs[0].NomRes)
	}
}

// TestRealSample runs against a real B3 file when DIDI_SAMPLE points to one
// (TXT or ZIP). It is skipped otherwise so the repo never carries B3 data.
func TestRealSample(t *testing.T) {
	path := os.Getenv("DIDI_SAMPLE")
	if path == "" {
		t.Skip("DIDI_SAMPLE not set")
	}
	src, err := cotahist.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	r := cotahist.NewReader(src)
	if _, err := r.Header(); err != nil {
		t.Fatal(err)
	}
	n, cash := 0, 0
	seen := map[string]bool{}
	for {
		q, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		n++
		if q.TpMerc == cotahist.MarketCash {
			cash++
			key := q.TradeDate.String() + "|" + q.CodNeg + "|" + q.TpMerc + "|" + q.PrazoT + "|" + q.CodBDI
			if seen[key] {
				t.Errorf("identity key collision: %s", key)
			}
			seen[key] = true
		}
		if q.PreMax < q.PreMin {
			t.Errorf("line %d: high %s < low %s", q.Line, q.PreMax, q.PreMin)
		}
	}
	tr := r.Trailer()
	t.Logf("%s: %d quotes (%d cash market), trailer total %d", src.EntryName, n, cash, tr.TotalRecords)
	if int64(n)+2 != tr.TotalRecords {
		t.Errorf("count mismatch")
	}
	_ = dec.Cents(0)
}
