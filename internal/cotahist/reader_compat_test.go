package cotahist_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/types/civil"
)

// B3 changed what TOTREG counts in the 2025 annual file: quotes only, not
// every line. Both conventions must be accepted.
func TestTrailerCountsQuotesOnly(t *testing.T) {
	good := cotahisttest.Build("COTAHIST.2025", civil.Of(2025, 12, 30), []cotahist.Quote{
		cotahisttest.Cash("ABCD3", civil.Of(2025, 1, 2), 1000),
		cotahisttest.Cash("ABCD3", civil.Of(2025, 1, 3), 1000),
	})
	// Builder writes "all lines" (4); rewrite trailer to "quotes only" (2).
	data := bytes.Replace(good, []byte("00000000004"), []byte("00000000002"), 1)
	if bytes.Equal(data, good) {
		t.Fatal("test setup: trailer not rewritten")
	}
	_, qs, tr, err := readAll(t, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 2 || tr.TotalRecords != 2 {
		t.Errorf("quotes=%d total=%d", len(qs), tr.TotalRecords)
	}
	// Off by anything else is still an error.
	bad := bytes.Replace(good, []byte("00000000004"), []byte("00000000003"), 1)
	if _, _, _, err := readAll(t, bad); err == nil {
		t.Error("TOTREG=3 for 2 quotes should fail")
	}
}

// Seen in COTAHIST_A2026: one record with a UTF-8 encoded accented letter in
// an otherwise Latin-1 file, making the line 246 bytes.
func TestUTF8RecordIsFoldedToLatin1(t *testing.T) {
	q := cotahisttest.Cash("FR0T5L", civil.Of(2026, 10, 22), 1000)
	q.NomRes = "FROTA OCEANI"
	line := cotahisttest.Line(q)
	// Replace the 'A' of OCEANI (NOMRES col 28..39) with UTF-8 "Â" (2 bytes).
	i := strings.Index(line, "OCEANI")
	utf8Line := line[:i+3] + "\xc3\x82" + line[i+4:]
	if len(utf8Line) != 246 {
		t.Fatalf("setup: %d bytes", len(utf8Line))
	}
	data := strings.Join([]string{
		"00COTAHIST.2026BOVESPA 20261106" + strings.Repeat(" ", 214),
		utf8Line,
		"99COTAHIST.2026BOVESPA 2026110600000000001" + strings.Repeat(" ", 203),
	}, "\r\n")
	_, qs, _, err := readAll(t, []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if qs[0].NomRes != "FROTA OCEÂNI" || qs[0].CodNeg != "FR0T5L" || qs[0].PreUlt != 1000 {
		t.Errorf("got %q %q %s", qs[0].NomRes, qs[0].CodNeg, qs[0].PreUlt)
	}

	// A genuinely over-long ASCII line is still rejected.
	data = strings.Join([]string{
		"00COTAHIST.2026BOVESPA 20261106" + strings.Repeat(" ", 214),
		line + "X",
		"99COTAHIST.2026BOVESPA 2026110600000000001" + strings.Repeat(" ", 203),
	}, "\r\n")
	if _, _, _, err := readAll(t, []byte(data)); err == nil {
		t.Error("246-byte ASCII line accepted")
	}
}
