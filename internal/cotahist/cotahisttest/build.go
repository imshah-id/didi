// Package cotahisttest builds synthetic COTAHIST files for tests.
package cotahisttest

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Build renders a complete file (header, quotes, trailer) with CRLF line
// endings, exactly as B3 ships it.
func Build(archive string, generated civil.Date, quotes []cotahist.Quote) []byte {
	var b bytes.Buffer
	hdr := fmt.Sprintf("00%-13s%-8s%s", archive, "BOVESPA", generated.Compact())
	b.WriteString(pad(hdr))
	b.WriteString("\r\n")
	for _, q := range quotes {
		b.WriteString(Line(q))
		b.WriteString("\r\n")
	}
	total := len(quotes) + 2
	tr := fmt.Sprintf("99%-13s%-8s%s%011d", archive, "BOVESPA", generated.Compact(), total)
	b.WriteString(pad(tr))
	b.WriteString("\r\n")
	return b.Bytes()
}

// Line renders a single 01 record (245 bytes, no line break).
func Line(q cotahist.Quote) string {
	if q.FatCot == 0 {
		q.FatCot = 1
	}
	if q.ModRef == "" {
		q.ModRef = "R$"
	}
	if q.DatVen.IsZero() {
		q.DatVen = civil.Of(9999, 12, 31)
	}
	var sb strings.Builder
	sb.WriteString("01")
	sb.WriteString(q.TradeDate.Compact())
	fmt.Fprintf(&sb, "%-2s", q.CodBDI)
	fmt.Fprintf(&sb, "%-12s", q.CodNeg)
	fmt.Fprintf(&sb, "%-3s", q.TpMerc)
	fmt.Fprintf(&sb, "%-12s", q.NomRes)
	fmt.Fprintf(&sb, "%-10s", q.Especi)
	fmt.Fprintf(&sb, "%-3s", q.PrazoT)
	fmt.Fprintf(&sb, "%-4s", q.ModRef)
	for _, c := range []dec.Cents{q.PreAbe, q.PreMax, q.PreMin, q.PreMed, q.PreUlt, q.PreOfc, q.PreOfv} {
		fmt.Fprintf(&sb, "%013d", int64(c))
	}
	fmt.Fprintf(&sb, "%05d", q.TotNeg)
	fmt.Fprintf(&sb, "%018d", q.QuaTot)
	fmt.Fprintf(&sb, "%018d", int64(q.VolTot))
	fmt.Fprintf(&sb, "%013d", int64(q.PreExe))
	ind := q.IndOpc
	if ind == "" {
		ind = "0"
	}
	sb.WriteString(ind[:1])
	sb.WriteString(q.DatVen.Compact())
	fmt.Fprintf(&sb, "%07d", q.FatCot)
	fmt.Fprintf(&sb, "%013d", q.PtoExe)
	fmt.Fprintf(&sb, "%-12s", q.CodIsi)
	fmt.Fprintf(&sb, "%-3s", q.DisMes)
	s := sb.String()
	if len(s) != cotahist.RecordLen {
		panic(fmt.Sprintf("cotahisttest: rendered %d bytes, want %d", len(s), cotahist.RecordLen))
	}
	return s
}

// Cash returns a plausible cash-market quote for ticker on date with the
// given close price in cents; other prices derive from it.
func Cash(ticker string, date civil.Date, close dec.Cents) cotahist.Quote {
	return cotahist.Quote{
		TradeDate: date,
		CodBDI:    "02",
		CodNeg:    ticker,
		TpMerc:    cotahist.MarketCash,
		NomRes:    strings.ToUpper(ticker[:4]) + " SA",
		Especi:    "ON",
		ModRef:    "R$",
		PreAbe:    close - 50,
		PreMax:    close + 100,
		PreMin:    close - 100,
		PreMed:    close,
		PreUlt:    close,
		PreOfc:    close - 1,
		PreOfv:    close + 1,
		TotNeg:    1000,
		QuaTot:    500000,
		VolTot:    close * 500000,
		FatCot:    1,
		CodIsi:    "BR" + strings.ToUpper(ticker[:4]) + "ACNOR1",
		DisMes:    "100",
	}
}

func pad(s string) string {
	if len(s) > cotahist.RecordLen {
		panic("cotahisttest: record too long")
	}
	return s + strings.Repeat(" ", cotahist.RecordLen-len(s))
}
