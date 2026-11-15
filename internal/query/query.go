// Package query is the read side of Didi: the single interpretation of the
// data that every adapter (CLI, MCP, future platform) must go through.
//
// Every response carries the base revision it was produced at, and history
// pages carry a cursor bound to that revision so a client never stitches
// pages from different states of the base together.
package query

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Notes are the semantic caveats that travel with every price response
// (PRD §6). Adapters must surface them to the consumer.
var Notes = []string{
	"Prices are nominal, as quoted on the trading day: NOT adjusted for dividends, splits, reverse splits or inflation. Do not read a price series as total return.",
	"Each row carries its own currency (modref) and quotation factor (fatcot). A fatcot of 1000 means the price is for a lot of 1000 units. Rows with different fatcot or modref are not directly comparable.",
	"A date with no row means no observation in the base for that instrument; it is not a zero and is not filled forward.",
	"Tickers (codneg) are not permanent identities; the same company may appear under different codes over time. No reconciliation is applied.",
	"Volume is financial volume (currency); quantity is the number of units traded. They are different things.",
}

// Limits.
const (
	DefaultPageSize = 500
	MaxPageSize     = 5000
	DefaultSearch   = 50
	MaxSearch       = 500
)

// ErrRevisionChanged is returned when a cursor was issued at a different
// base revision; the client must restart the query.
var ErrRevisionChanged = errors.New("query: base revision changed since this cursor was issued; restart the query")

// ErrBadCursor is returned for an unparsable cursor.
var ErrBadCursor = errors.New("query: invalid cursor")

// Service answers queries against a store.
type Service struct {
	db *store.DB
}

// New wraps a store.
func New(db *store.DB) *Service { return &Service{db: db} }

// Revision returns the current base revision.
func (s *Service) Revision(ctx context.Context) (int64, error) {
	return store.Revision(ctx, s.db)
}

// Instrument is an identity observed in the base plus its latest descriptors.
type Instrument struct {
	ID           int64      `json:"id"`
	CodNeg       string     `json:"codneg"`
	TpMerc       string     `json:"tpmerc"`
	CodBDI       string     `json:"codbdi"`
	PrazoT       string     `json:"prazot,omitempty"`
	NomRes       string     `json:"nomres"`
	Especi       string     `json:"especi"`
	CodIsi       string     `json:"codisi"`
	FirstDate    civil.Date `json:"first_date"`
	LastDate     civil.Date `json:"last_date"`
	Observations int64      `json:"observations"`
}

const instrumentCols = `i.id, i.codneg, i.tpmerc, i.codbdi, i.prazot, i.nomres, i.especi, i.codisi,
	COALESCE(i.first_date, ''), COALESCE(i.last_date, ''), i.obs_count`

func scanInstrument(sc interface{ Scan(...any) error }) (Instrument, error) {
	var in Instrument
	var first, last string
	err := sc.Scan(&in.ID, &in.CodNeg, &in.TpMerc, &in.CodBDI, &in.PrazoT, &in.NomRes, &in.Especi, &in.CodIsi,
		&first, &last, &in.Observations)
	if err != nil {
		return in, err
	}
	if first != "" {
		in.FirstDate, _ = civil.Parse(first)
	}
	if last != "" {
		in.LastDate, _ = civil.Parse(last)
	}
	return in, nil
}

// InstrumentFilter narrows instruments by identity attributes.
type InstrumentFilter struct {
	CodNeg string `json:"codneg,omitempty"` // exact ticker
	TpMerc string `json:"tpmerc,omitempty"`
	CodBDI string `json:"codbdi,omitempty"`
}

func (f InstrumentFilter) where() (string, []any) {
	var w []string
	var args []any
	if f.CodNeg != "" {
		w = append(w, "i.codneg = ?")
		args = append(args, strings.ToUpper(strings.TrimSpace(f.CodNeg)))
	}
	if f.TpMerc != "" {
		w = append(w, "i.tpmerc = ?")
		args = append(args, f.TpMerc)
	}
	if f.CodBDI != "" {
		w = append(w, "i.codbdi = ?")
		args = append(args, f.CodBDI)
	}
	if len(w) == 0 {
		return "1=1", nil
	}
	return strings.Join(w, " AND "), args
}

// SearchParams drive SearchInstruments.
type SearchParams struct {
	// Text matches a ticker prefix, a substring of the short name, or an exact ISIN.
	Text   string
	TpMerc string
	CodBDI string
	Limit  int
	// Cursor continues a previous page (bound to the base revision).
	Cursor string
	// GroupBy, when set, returns aggregates instead of instruments:
	// "codbdi", "especi" or "codbdi,especi".
	GroupBy string
}

// SearchGroup is one aggregate row of a grouped search.
type SearchGroup struct {
	CodBDI      string     `json:"codbdi,omitempty"`
	Especi      string     `json:"especi,omitempty"`
	Instruments int64      `json:"instruments"`
	FirstDate   civil.Date `json:"first_date"`
	LastDate    civil.Date `json:"last_date"`
}

// SearchResult is the answer to SearchInstruments.
type SearchResult struct {
	Revision    int64         `json:"revision"`
	Total       int64         `json:"total_matching"` // instruments matching the filter, before paging
	Instruments []Instrument  `json:"instruments"`
	NextCursor  string        `json:"next_cursor,omitempty"`
	Groups      []SearchGroup `json:"groups,omitempty"`
}

type searchCursor struct {
	Rev    int64  `json:"r"`
	CodNeg string `json:"c"`
	TpMerc string `json:"m"`
	CodBDI string `json:"b"`
	PrazoT string `json:"p"`
}

// SearchInstruments finds instruments observed in the base, paginated in
// (codneg, tpmerc, codbdi, prazot) order, or aggregated when GroupBy is set.
func (s *Service) SearchInstruments(ctx context.Context, p SearchParams) (*SearchResult, error) {
	limit := clamp(p.Limit, DefaultSearch, MaxSearch)
	where, args := InstrumentFilter{TpMerc: p.TpMerc, CodBDI: p.CodBDI}.where()
	if t := strings.ToUpper(strings.TrimSpace(p.Text)); t != "" {
		where += " AND (i.codneg LIKE ? OR i.nomres LIKE ? OR i.codisi = ?)"
		args = append(args, t+"%", "%"+t+"%", t)
	}
	rev, err := s.Revision(ctx)
	if err != nil {
		return nil, err
	}
	res := &SearchResult{Revision: rev, Instruments: []Instrument{}}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM instruments i WHERE `+where, args...).Scan(&res.Total); err != nil {
		return nil, err
	}

	if p.GroupBy != "" {
		res.Groups, err = s.searchGroups(ctx, p.GroupBy, where, args)
		return res, err
	}

	if p.Cursor != "" {
		var c searchCursor
		b, derr := base64.RawURLEncoding.DecodeString(p.Cursor)
		if derr != nil || json.Unmarshal(b, &c) != nil || c.CodNeg == "" {
			return nil, ErrBadCursor
		}
		if c.Rev != rev {
			return nil, ErrRevisionChanged
		}
		where += " AND (i.codneg, i.tpmerc, i.codbdi, i.prazot) > (?, ?, ?, ?)"
		args = append(args, c.CodNeg, c.TpMerc, c.CodBDI, c.PrazoT)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+instrumentCols+` FROM instruments i WHERE `+where+
		` ORDER BY i.codneg, i.tpmerc, i.codbdi, i.prazot LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		in, err := scanInstrument(rows)
		if err != nil {
			return nil, err
		}
		res.Instruments = append(res.Instruments, in)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(res.Instruments) > limit {
		res.Instruments = res.Instruments[:limit]
		last := res.Instruments[limit-1]
		b, _ := json.Marshal(searchCursor{Rev: rev, CodNeg: last.CodNeg, TpMerc: last.TpMerc, CodBDI: last.CodBDI, PrazoT: last.PrazoT})
		res.NextCursor = base64.RawURLEncoding.EncodeToString(b)
	}
	return res, nil
}

func (s *Service) searchGroups(ctx context.Context, groupBy, where string, args []any) ([]SearchGroup, error) {
	var cols []string
	for _, g := range strings.Split(groupBy, ",") {
		switch strings.TrimSpace(g) {
		case "codbdi":
			cols = append(cols, "i.codbdi")
		case "especi":
			cols = append(cols, "i.especi")
		default:
			return nil, fmt.Errorf("query: group_by accepts codbdi, especi or codbdi,especi; got %q", g)
		}
	}
	sel := strings.Join(cols, ", ")
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+sel+`, COUNT(*), COALESCE(MIN(i.first_date), ''), COALESCE(MAX(i.last_date), '')
		FROM instruments i WHERE `+where+` GROUP BY `+sel+` ORDER BY `+sel, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SearchGroup{}
	for rows.Next() {
		var g SearchGroup
		var first, last string
		dst := []any{}
		for _, c := range cols {
			if c == "i.codbdi" {
				dst = append(dst, &g.CodBDI)
			} else {
				dst = append(dst, &g.Especi)
			}
		}
		dst = append(dst, &g.Instruments, &first, &last)
		if err := rows.Scan(dst...); err != nil {
			return nil, err
		}
		if first != "" {
			g.FirstDate, _ = civil.Parse(first)
			g.LastDate, _ = civil.Parse(last)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Service) instruments(ctx context.Context, f InstrumentFilter) ([]Instrument, error) {
	where, args := f.where()
	rows, err := s.db.QueryContext(ctx, `SELECT `+instrumentCols+` FROM instruments i WHERE `+where+
		` ORDER BY i.codneg, i.tpmerc, i.codbdi, i.prazot`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Instrument
	for rows.Next() {
		in, err := scanInstrument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// Observation is one instrument on one trading day, with provenance.
type Observation struct {
	InstrumentID int64      `json:"instrument_id"`
	CodNeg       string     `json:"codneg"`
	TpMerc       string     `json:"tpmerc"`
	CodBDI       string     `json:"codbdi"`
	TradeDate    civil.Date `json:"trade_date"`
	NomRes       string     `json:"nomres"`
	Especi       string     `json:"especi"`
	ModRef       string     `json:"currency"`
	FatCot       int64      `json:"fatcot"`
	CodIsi       string     `json:"codisi"`
	DisMes       string     `json:"dismes"`
	Open         dec.Cents  `json:"open"`
	High         dec.Cents  `json:"high"`
	Low          dec.Cents  `json:"low"`
	Average      dec.Cents  `json:"average"`
	Close        dec.Cents  `json:"close"`
	Bid          dec.Cents  `json:"bid"`
	Ask          dec.Cents  `json:"ask"`
	Trades       int64      `json:"trades"`
	Quantity     int64      `json:"quantity"`
	Volume       dec.Cents  `json:"volume"`
	ImportID     int64      `json:"import_id"`
	Line         int64      `json:"line"`
}

const observationCols = `o.instrument_id, i.codneg, i.tpmerc, i.codbdi, o.trade_date,
	o.nomres, o.especi, o.modref, o.fatcot, o.codisi, o.dismes,
	o.preabe, o.premax, o.premin, o.premed, o.preult, o.preofc, o.preofv,
	o.totneg, o.quatot, o.voltot, o.import_id, o.line_no`

func scanObservation(sc interface{ Scan(...any) error }) (Observation, error) {
	var o Observation
	var date string
	err := sc.Scan(&o.InstrumentID, &o.CodNeg, &o.TpMerc, &o.CodBDI, &date,
		&o.NomRes, &o.Especi, &o.ModRef, &o.FatCot, &o.CodIsi, &o.DisMes,
		&o.Open, &o.High, &o.Low, &o.Average, &o.Close, &o.Bid, &o.Ask,
		&o.Trades, &o.Quantity, &o.Volume, &o.ImportID, &o.Line)
	if err != nil {
		return o, err
	}
	o.TradeDate, err = civil.Parse(date)
	return o, err
}

// HistoryParams select a daily series.
type HistoryParams struct {
	InstrumentFilter
	From   civil.Date // inclusive; zero = open
	To     civil.Date // inclusive; zero = open
	Limit  int
	Cursor string
}

// HistoryPage is one page of a series, ordered by (trade_date, instrument).
type HistoryPage struct {
	Revision    int64         `json:"revision"`
	Instruments []Instrument  `json:"instruments"` // what the filter matched; empty = unknown ticker
	From        civil.Date    `json:"from"`
	To          civil.Date    `json:"to"`
	Items       []Observation `json:"items"`
	NextCursor  string        `json:"next_cursor,omitempty"`
	Notes       []string      `json:"notes"`
}

type cursor struct {
	Rev  int64  `json:"r"`
	Date string `json:"d"`
	IID  int64  `json:"i"`
}

func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return c, ErrBadCursor
	}
	if err := json.Unmarshal(b, &c); err != nil || c.Date == "" {
		return c, ErrBadCursor
	}
	return c, nil
}

// History returns daily observations for the instruments matching the
// filter, inside [From, To].
func (s *Service) History(ctx context.Context, p HistoryParams) (*HistoryPage, error) {
	if p.CodNeg == "" {
		return nil, errors.New("query: codneg is required")
	}
	if !p.From.IsZero() && !p.To.IsZero() && p.To.Before(p.From) {
		return nil, fmt.Errorf("query: 'to' (%s) is before 'from' (%s)", p.To, p.From)
	}
	limit := clamp(p.Limit, DefaultPageSize, MaxPageSize)

	rev, err := s.Revision(ctx)
	if err != nil {
		return nil, err
	}
	var after *cursor
	if p.Cursor != "" {
		c, err := decodeCursor(p.Cursor)
		if err != nil {
			return nil, err
		}
		if c.Rev != rev {
			return nil, ErrRevisionChanged
		}
		after = &c
	}

	ins, err := s.instruments(ctx, p.InstrumentFilter)
	if err != nil {
		return nil, err
	}
	page := &HistoryPage{Revision: rev, Instruments: ins, From: p.From, To: p.To, Items: []Observation{}, Notes: Notes}
	if ins == nil {
		page.Instruments = []Instrument{}
		return page, nil
	}

	where, args := p.InstrumentFilter.where()
	if !p.From.IsZero() {
		where += " AND o.trade_date >= ?"
		args = append(args, p.From.String())
	}
	if !p.To.IsZero() {
		where += " AND o.trade_date <= ?"
		args = append(args, p.To.String())
	}
	if after != nil {
		where += " AND (o.trade_date > ? OR (o.trade_date = ? AND o.instrument_id > ?))"
		args = append(args, after.Date, after.Date, after.IID)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+observationCols+`
		FROM observations o JOIN instruments i ON i.id = o.instrument_id
		WHERE `+where+`
		ORDER BY o.trade_date, o.instrument_id
		LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		o, err := scanObservation(rows)
		if err != nil {
			return nil, err
		}
		page.Items = append(page.Items, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[limit-1]
		page.NextCursor = encodeCursor(cursor{Rev: rev, Date: last.TradeDate.String(), IID: last.InstrumentID})
	}
	return page, nil
}

// LatestQuote is the most recent observation of one instrument.
type LatestQuote struct {
	Instrument Instrument  `json:"instrument"`
	Latest     Observation `json:"latest"`
}

// LatestResult answers Latest.
type LatestResult struct {
	Revision int64         `json:"revision"`
	Quotes   []LatestQuote `json:"quotes"`
	NotFound []string      `json:"not_found"` // tickers with no instrument in the base
	Notes    []string      `json:"notes"`
}

// Latest returns the last observation of each instrument matching the given
// tickers (all BDIs/markets unless narrowed).
func (s *Service) Latest(ctx context.Context, codnegs []string, f InstrumentFilter) (*LatestResult, error) {
	rev, err := s.Revision(ctx)
	if err != nil {
		return nil, err
	}
	res := &LatestResult{Revision: rev, Quotes: []LatestQuote{}, NotFound: []string{}, Notes: Notes}
	seen := map[string]bool{}
	for _, c := range codnegs {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		f.CodNeg = c
		ins, err := s.instruments(ctx, f)
		if err != nil {
			return nil, err
		}
		if len(ins) == 0 {
			res.NotFound = append(res.NotFound, c)
			continue
		}
		for _, in := range ins {
			if in.LastDate.IsZero() {
				continue
			}
			row := s.db.QueryRowContext(ctx, `
				SELECT `+observationCols+`
				FROM observations o JOIN instruments i ON i.id = o.instrument_id
				WHERE o.instrument_id = ? AND o.trade_date = ?`, in.ID, in.LastDate.String())
			o, err := scanObservation(row)
			if err != nil {
				return nil, err
			}
			res.Quotes = append(res.Quotes, LatestQuote{Instrument: in, Latest: o})
		}
	}
	return res, nil
}

// Granularity of coverage buckets.
type Granularity string

const (
	ByYear  Granularity = "year"
	ByMonth Granularity = "month"
)

// CoverageParams select what to summarise.
type CoverageParams struct {
	InstrumentFilter
	Granularity Granularity // default year
}

// Bucket counts observations in a period ("2024" or "2024-03").
type Bucket struct {
	Period string `json:"period"`
	Count  int64  `json:"count"`
}

// InstrumentCoverage is coverage of a single instrument.
type InstrumentCoverage struct {
	Instrument Instrument `json:"instrument"`
	Buckets    []Bucket   `json:"buckets"`
}

// CoverageResult answers Coverage.
type CoverageResult struct {
	Revision      int64                `json:"revision"`
	Instruments   int64                `json:"instruments"`
	Observations  int64                `json:"observations"`
	FirstDate     civil.Date           `json:"first_date"`
	LastDate      civil.Date           `json:"last_date"`
	Buckets       []Bucket             `json:"buckets"`
	PerInstrument []InstrumentCoverage `json:"per_instrument,omitempty"` // only when codneg given
	Note          string               `json:"note"`
}

// Coverage reports what the base holds for the filter. Counts of observed
// dates do not prove that every expected trading session is present.
func (s *Service) Coverage(ctx context.Context, p CoverageParams) (*CoverageResult, error) {
	rev, err := s.Revision(ctx)
	if err != nil {
		return nil, err
	}
	g := p.Granularity
	if g == "" {
		g = ByYear
	}
	var periodExpr string
	switch g {
	case ByYear:
		periodExpr = "substr(o.trade_date, 1, 4)"
	case ByMonth:
		periodExpr = "substr(o.trade_date, 1, 7)"
	default:
		return nil, fmt.Errorf("query: unknown granularity %q", g)
	}
	where, args := p.InstrumentFilter.where()
	res := &CoverageResult{
		Revision: rev, Buckets: []Bucket{},
		Note: "Counts are observed rows; a count alone does not prove every expected trading session is present.",
	}
	var first, last sql.NullString
	err = s.db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT o.instrument_id), COUNT(*), MIN(o.trade_date), MAX(o.trade_date)
		FROM observations o JOIN instruments i ON i.id = o.instrument_id WHERE `+where, args...).
		Scan(&res.Instruments, &res.Observations, &first, &last)
	if err != nil {
		return nil, err
	}
	if first.Valid {
		res.FirstDate, _ = civil.Parse(first.String)
		res.LastDate, _ = civil.Parse(last.String)
	}
	res.Buckets, err = s.buckets(ctx, periodExpr, where, args)
	if err != nil {
		return nil, err
	}
	if p.CodNeg != "" {
		ins, err := s.instruments(ctx, p.InstrumentFilter)
		if err != nil {
			return nil, err
		}
		for _, in := range ins {
			b, err := s.buckets(ctx, periodExpr, "o.instrument_id = ?", []any{in.ID})
			if err != nil {
				return nil, err
			}
			res.PerInstrument = append(res.PerInstrument, InstrumentCoverage{Instrument: in, Buckets: b})
		}
	}
	return res, nil
}

func (s *Service) buckets(ctx context.Context, periodExpr, where string, args []any) ([]Bucket, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+periodExpr+` AS p, COUNT(*)
		FROM observations o JOIN instruments i ON i.id = o.instrument_id
		WHERE `+where+` GROUP BY p ORDER BY p`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bucket{}
	for rows.Next() {
		var b Bucket
		if err := rows.Scan(&b.Period, &b.Count); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Import is one recorded import attempt.
type Import struct {
	ID            int64      `json:"id"`
	FileName      string     `json:"file_name"`
	SourcePath    string     `json:"source_path"`
	StoredPath    string     `json:"stored_path,omitempty"`
	SHA256        string     `json:"sha256"`
	SizeBytes     int64      `json:"size_bytes"`
	ArchiveName   string     `json:"archive_name,omitempty"`
	GeneratedOn   civil.Date `json:"generated_on"`
	StartedAt     string     `json:"started_at"`
	FinishedAt    string     `json:"finished_at,omitempty"`
	Status        string     `json:"status"`
	Revision      int64      `json:"revision"`
	RecordsTotal  int64      `json:"records_total"`
	Accepted      int64      `json:"accepted"`
	Duplicated    int64      `json:"duplicated"`
	Conflicted    int64      `json:"conflicted"`
	OutOfScope    int64      `json:"out_of_scope"`
	Rejected      int64      `json:"rejected"`
	OpenConflicts int64      `json:"open_conflicts"`
	Note          string     `json:"note,omitempty"`
}

// ImportsParams page through imports, newest first.
type ImportsParams struct {
	Status   string // completed | failed | noop | "" for all
	Limit    int
	BeforeID int64 // cursor: return imports with id < BeforeID
}

// ImportsResult answers ListImports.
type ImportsResult struct {
	Revision     int64    `json:"revision"`
	Imports      []Import `json:"imports"`
	NextBeforeID int64    `json:"next_before_id,omitempty"`
}

// ListImports returns import history.
func (s *Service) ListImports(ctx context.Context, p ImportsParams) (*ImportsResult, error) {
	limit := clamp(p.Limit, 50, MaxSearch)
	rev, err := s.Revision(ctx)
	if err != nil {
		return nil, err
	}
	where := "1=1"
	var args []any
	if p.Status != "" {
		where += " AND m.status = ?"
		args = append(args, p.Status)
	}
	if p.BeforeID > 0 {
		where += " AND m.id < ?"
		args = append(args, p.BeforeID)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.file_name, m.source_path, COALESCE(m.stored_path, ''), m.sha256, m.size_bytes,
		       COALESCE(m.archive_name, ''), COALESCE(m.generated_on, ''), m.started_at, COALESCE(m.finished_at, ''),
		       m.status, COALESCE(m.revision, 0), m.records_total, m.accepted, m.duplicated, m.conflicted,
		       m.out_of_scope, m.rejected, COALESCE(m.note, ''),
		       (SELECT COUNT(*) FROM conflicts c WHERE c.import_id = m.id AND c.resolved_at IS NULL)
		FROM imports m WHERE `+where+` ORDER BY m.id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := &ImportsResult{Revision: rev, Imports: []Import{}}
	for rows.Next() {
		var im Import
		var gen string
		if err := rows.Scan(&im.ID, &im.FileName, &im.SourcePath, &im.StoredPath, &im.SHA256, &im.SizeBytes,
			&im.ArchiveName, &gen, &im.StartedAt, &im.FinishedAt, &im.Status, &im.Revision,
			&im.RecordsTotal, &im.Accepted, &im.Duplicated, &im.Conflicted, &im.OutOfScope, &im.Rejected,
			&im.Note, &im.OpenConflicts); err != nil {
			return nil, err
		}
		if gen != "" {
			im.GeneratedOn, _ = civil.Parse(gen)
		}
		res.Imports = append(res.Imports, im)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(res.Imports) > limit {
		res.Imports = res.Imports[:limit]
		res.NextBeforeID = res.Imports[limit-1].ID
	}
	return res, nil
}

// Conflict is a recorded disagreement between two sources for one observation.
type Conflict struct {
	ID               int64           `json:"id"`
	CodNeg           string          `json:"codneg"`
	TpMerc           string          `json:"tpmerc"`
	CodBDI           string          `json:"codbdi"`
	TradeDate        civil.Date      `json:"trade_date"`
	ExistingImportID int64           `json:"existing_import_id"`
	ExistingLine     int64           `json:"existing_line"`
	ImportID         int64           `json:"import_id"`
	Line             int64           `json:"line"`
	Existing         json.RawMessage `json:"existing"`
	Incoming         json.RawMessage `json:"incoming"`
	DetectedAt       string          `json:"detected_at"`
	ResolvedAt       string          `json:"resolved_at,omitempty"`
	Resolution       string          `json:"resolution,omitempty"`
	Reason           string          `json:"reason,omitempty"`
}

// ConflictsParams filter conflicts.
type ConflictsParams struct {
	ImportID        int64
	IncludeResolved bool
	Limit           int
}

// ListConflicts returns conflicts, open ones first.
func (s *Service) ListConflicts(ctx context.Context, p ConflictsParams) ([]Conflict, error) {
	limit := clamp(p.Limit, 100, MaxPageSize)
	where := "1=1"
	var args []any
	if p.ImportID > 0 {
		where += " AND c.import_id = ?"
		args = append(args, p.ImportID)
	}
	if !p.IncludeResolved {
		where += " AND c.resolved_at IS NULL"
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, i.codneg, i.tpmerc, i.codbdi, c.trade_date, c.existing_import_id, c.existing_line_no,
		       c.import_id, c.line_no, c.existing_json, c.incoming_json, c.detected_at,
		       COALESCE(c.resolved_at, ''), COALESCE(c.resolution, ''), COALESCE(c.reason, '')
		FROM conflicts c JOIN instruments i ON i.id = c.instrument_id
		WHERE `+where+` ORDER BY c.resolved_at IS NOT NULL, c.id LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Conflict{}
	for rows.Next() {
		var c Conflict
		var date, ex, inc string
		if err := rows.Scan(&c.ID, &c.CodNeg, &c.TpMerc, &c.CodBDI, &date, &c.ExistingImportID, &c.ExistingLine,
			&c.ImportID, &c.Line, &ex, &inc, &c.DetectedAt, &c.ResolvedAt, &c.Resolution, &c.Reason); err != nil {
			return nil, err
		}
		c.TradeDate, _ = civil.Parse(date)
		c.Existing, c.Incoming = json.RawMessage(ex), json.RawMessage(inc)
		out = append(out, c)
	}
	return out, rows.Err()
}

func clamp(n, def, max int) int {
	if n <= 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

// Instruments lists every instrument matching the filter, in (codneg,
// tpmerc, codbdi, prazot) order, without paging. It is meant for derivations
// that walk a whole class of instruments (screen); assistants and clients
// page through SearchInstruments instead.
func (s *Service) Instruments(ctx context.Context, f InstrumentFilter) ([]Instrument, error) {
	return s.instruments(ctx, f)
}

// RecentVolumes returns the financial volume of the last n observations of
// one instrument, newest first. Fewer than n values means the instrument has
// fewer observations.
func (s *Service) RecentVolumes(ctx context.Context, instrumentID int64, n int) ([]dec.Cents, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.voltot FROM observations o WHERE o.instrument_id = ? ORDER BY o.trade_date DESC LIMIT ?`, instrumentID, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []dec.Cents
	for rows.Next() {
		var v dec.Cents
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
