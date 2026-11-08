// Package cotahist reads B3's COTAHIST fixed-width historical quote files.
//
// The file is a sequence of 245-byte records terminated by CRLF (or LF):
//
//	00  header   — one, first line
//	01  quote    — zero or more
//	99  trailer  — one, last line; carries the total record count
//
// Positions below are 1-indexed and inclusive, exactly as printed in the
// official layout (SeriesHistoricas_Layout.pdf) so they can be checked
// against it without arithmetic. Verified against a real daily file
// (COTAHIST_D02032026) on 2026-11-08.
package cotahist

// RecordLen is the fixed length of every record, excluding the line break.
const RecordLen = 245

// Record type codes (TIPREG).
const (
	TypeHeader  = "00"
	TypeQuote   = "01"
	TypeTrailer = "99"
)

// MarketCash is the TPMERC code for the cash ("à vista") market, the only
// market Didi persists in the MVP.
const MarketCash = "010"

// span is a 1-indexed inclusive column range.
type span struct{ from, to int }

// Header / trailer fields (record types 00 and 99).
var (
	fTipReg = span{1, 2}
	fNomArq = span{3, 15}  // "COTAHIST.AAAA"
	fCodOri = span{16, 23} // "BOVESPA"
	fDatGer = span{24, 31} // AAAAMMDD, file generation date
	fTotReg = span{32, 42} // trailer only: total records incl. header and trailer
)

// Quote fields (record type 01).
var (
	fData   = span{3, 10}    // trade date AAAAMMDD
	fCodBDI = span{11, 12}   // BDI code
	fCodNeg = span{13, 24}   // ticker
	fTpMerc = span{25, 27}   // market type
	fNomRes = span{28, 39}   // short company name
	fEspeci = span{40, 49}   // paper specification (ON, PN, UNT, CI...)
	fPrazoT = span{50, 52}   // term in days (term market only)
	fModRef = span{53, 56}   // reference currency ("R$")
	fPreAbe = span{57, 69}   // open         11+2
	fPreMax = span{70, 82}   // high         11+2
	fPreMin = span{83, 95}   // low          11+2
	fPreMed = span{96, 108}  // average      11+2
	fPreUlt = span{109, 121} // last/close   11+2
	fPreOfc = span{122, 134} // best bid     11+2
	fPreOfv = span{135, 147} // best ask     11+2
	fTotNeg = span{148, 152} // number of trades
	fQuaTot = span{153, 170} // quantity traded
	fVolTot = span{171, 188} // financial volume 16+2
	fPreExe = span{189, 201} // strike price 11+2 (options)
	fIndOpc = span{202, 202} // strike correction indicator (options)
	fDatVen = span{203, 210} // expiry AAAAMMDD (options/term)
	fFatCot = span{211, 217} // quotation factor: 1 = per unit, 1000 = per thousand
	fPtoExe = span{218, 230} // strike in points 7+6 (options)
	fCodIsi = span{231, 242} // ISIN
	fDisMes = span{243, 245} // distribution number
)

// get slices a 245-byte record by a 1-indexed inclusive span.
func (s span) get(rec []byte) []byte { return rec[s.from-1 : s.to] }
