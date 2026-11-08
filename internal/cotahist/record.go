package cotahist

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Header is the 00 record.
type Header struct {
	ArchiveName string     // NOMARQ, e.g. "COTAHIST.2026"
	Origin      string     // CODORI, e.g. "BOVESPA"
	GeneratedOn civil.Date // DATGER
}

// Trailer is the 99 record.
type Trailer struct {
	Header
	TotalRecords int64 // TOTREG: every line in the file, header and trailer included
}

// Quote is one 01 record: one instrument on one trading day.
//
// Monetary fields are in MODREF currency, per FATCOT units (a FATCOT of 1000
// means the price is for a lot of one thousand). Nothing here is adjusted
// for corporate actions or inflation.
type Quote struct {
	Line int // 1-based line number in the source file, for provenance

	TradeDate civil.Date
	CodBDI    string
	CodNeg    string
	TpMerc    string
	NomRes    string
	Especi    string
	PrazoT    string
	ModRef    string

	PreAbe dec.Cents
	PreMax dec.Cents
	PreMin dec.Cents
	PreMed dec.Cents
	PreUlt dec.Cents
	PreOfc dec.Cents
	PreOfv dec.Cents

	TotNeg int64
	QuaTot int64
	VolTot dec.Cents

	// Derivatives-only fields; kept so the parser is complete, not persisted
	// for the cash market.
	PreExe dec.Cents
	IndOpc string
	DatVen civil.Date
	FatCot int64
	PtoExe int64 // 7+6 implied decimals, raw
	CodIsi string
	DisMes string
}

// FieldError describes a malformed field in a specific record.
type FieldError struct {
	Line  int
	Field string
	Value string
	Err   error
}

func (e *FieldError) Error() string {
	return fmt.Sprintf("line %d: field %s=%q: %v", e.Line, e.Field, e.Value, e.Err)
}

func (e *FieldError) Unwrap() error { return e.Err }

// text decodes a Latin-1 fixed-width field and trims trailing padding.
func text(rec []byte, s span) string {
	b := s.get(rec)
	// COTAHIST is ISO-8859-1; map each byte to its code point so accented
	// names survive. ASCII passes through unchanged.
	var sb strings.Builder
	sb.Grow(len(b))
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return strings.TrimRight(sb.String(), " ")
}

func digits(rec []byte, s span, name string, line int) (int64, error) {
	b := s.get(rec)
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, &FieldError{line, name, string(b), fmt.Errorf("expected digits")}
		}
	}
	n, err := strconv.ParseInt(string(b), 10, 64)
	if err != nil {
		return 0, &FieldError{line, name, string(b), err}
	}
	return n, nil
}

func money(rec []byte, s span, name string, line int) (dec.Cents, error) {
	n, err := digits(rec, s, name, line)
	return dec.Cents(n), err
}

func date(rec []byte, s span, name string, line int) (civil.Date, error) {
	raw := string(s.get(rec))
	d, err := civil.Parse(raw)
	if err != nil {
		return civil.Date{}, &FieldError{line, name, raw, err}
	}
	return d, nil
}

func parseHeader(rec []byte, line int) (*Header, error) {
	d, err := date(rec, fDatGer, "DATGER", line)
	if err != nil {
		return nil, err
	}
	return &Header{
		ArchiveName: text(rec, fNomArq),
		Origin:      text(rec, fCodOri),
		GeneratedOn: d,
	}, nil
}

func parseTrailer(rec []byte, line int) (*Trailer, error) {
	h, err := parseHeader(rec, line)
	if err != nil {
		return nil, err
	}
	n, err := digits(rec, fTotReg, "TOTREG", line)
	if err != nil {
		return nil, err
	}
	return &Trailer{Header: *h, TotalRecords: n}, nil
}

func parseQuote(rec []byte, line int) (*Quote, error) {
	q := &Quote{Line: line}
	var err error
	if q.TradeDate, err = date(rec, fData, "DATA", line); err != nil {
		return nil, err
	}
	q.CodBDI = text(rec, fCodBDI)
	q.CodNeg = text(rec, fCodNeg)
	q.TpMerc = text(rec, fTpMerc)
	q.NomRes = text(rec, fNomRes)
	q.Especi = text(rec, fEspeci)
	q.PrazoT = text(rec, fPrazoT)
	q.ModRef = text(rec, fModRef)

	if q.CodNeg == "" {
		return nil, &FieldError{line, "CODNEG", "", fmt.Errorf("empty ticker")}
	}
	if len(q.TpMerc) != 3 {
		return nil, &FieldError{line, "TPMERC", q.TpMerc, fmt.Errorf("expected 3 digits")}
	}

	type m struct {
		dst  *dec.Cents
		s    span
		name string
	}
	for _, f := range []m{
		{&q.PreAbe, fPreAbe, "PREABE"}, {&q.PreMax, fPreMax, "PREMAX"},
		{&q.PreMin, fPreMin, "PREMIN"}, {&q.PreMed, fPreMed, "PREMED"},
		{&q.PreUlt, fPreUlt, "PREULT"}, {&q.PreOfc, fPreOfc, "PREOFC"},
		{&q.PreOfv, fPreOfv, "PREOFV"}, {&q.VolTot, fVolTot, "VOLTOT"},
		{&q.PreExe, fPreExe, "PREEXE"},
	} {
		if *f.dst, err = money(rec, f.s, f.name, line); err != nil {
			return nil, err
		}
	}
	if q.TotNeg, err = digits(rec, fTotNeg, "TOTNEG", line); err != nil {
		return nil, err
	}
	if q.QuaTot, err = digits(rec, fQuaTot, "QUATOT", line); err != nil {
		return nil, err
	}
	q.IndOpc = text(rec, fIndOpc)
	// DATVEN is "99991231" for non-expiring papers; still a valid date.
	if q.DatVen, err = date(rec, fDatVen, "DATVEN", line); err != nil {
		return nil, err
	}
	if q.FatCot, err = digits(rec, fFatCot, "FATCOT", line); err != nil {
		return nil, err
	}
	if q.FatCot == 0 {
		return nil, &FieldError{line, "FATCOT", "0", fmt.Errorf("quotation factor cannot be zero")}
	}
	if q.PtoExe, err = digits(rec, fPtoExe, "PTOEXE", line); err != nil {
		return nil, err
	}
	q.CodIsi = text(rec, fCodIsi)
	q.DisMes = text(rec, fDisMes)
	return q, nil
}

// recordType returns the two-byte TIPREG of a record.
func recordType(rec []byte) string { return string(bytes.TrimRight(fTipReg.get(rec), " ")) }
