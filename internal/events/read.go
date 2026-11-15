package events

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// ListParams filter events.
type ListParams struct {
	ISIN     string
	CodNeg   string // resolved to the ISINs of matching instruments
	From     civil.Date
	To       civil.Date // on com_date
	Types    []string
	Statuses []string // default: confirmado and proposto
	Limit    int
	AfterID  int64 // cursor: events with id > AfterID
}

// ListResult answers List.
type ListResult struct {
	Revision    int64    `json:"revision"`
	ISINs       []string `json:"isins"` // what the filter resolved to
	Events      []Event  `json:"events"`
	NextAfterID int64    `json:"next_after_id,omitempty"`
	Notes       []string `json:"notes"`
}

var listNotes = []string{
	"Status 'proposto' events were suggested by the price detector and are NOT applied to adjusted series until confirmed. 'cancelado' events were superseded by a newer filing or a manual correction (see superseded_by).",
	"Type 'provento_dinheiro' means a cash distribution whose kind (dividend vs. interest on equity) the source did not state unequivocally.",
	"Values are GROSS per unit at the fixed 11-decimal scale of the CVM form; 'ex_date_derived' marks ex dates inferred from the base's trading calendar (first session after com_date).",
}

// List returns events, oldest com date first.
func (s *Service) List(ctx context.Context, p ListParams) (*ListResult, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 5000 {
		limit = 5000
	}
	rev, err := store.Revision(ctx, s.db)
	if err != nil {
		return nil, err
	}
	res := &ListResult{Revision: rev, ISINs: []string{}, Events: []Event{}, Notes: listNotes}

	var isins []string
	if p.ISIN != "" {
		isins = append(isins, strings.ToUpper(strings.TrimSpace(p.ISIN)))
	}
	if p.CodNeg != "" {
		rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT o.codisi FROM observations o JOIN instruments i ON i.id = o.instrument_id WHERE i.codneg = ? AND o.codisi <> ''`,
			strings.ToUpper(strings.TrimSpace(p.CodNeg)))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var is string
			if err := rows.Scan(&is); err != nil {
				rows.Close()
				return nil, err
			}
			isins = append(isins, is)
		}
		rows.Close()
		if len(isins) == 0 {
			return res, nil // unknown ticker: explicit emptiness
		}
	}
	res.ISINs = isins

	where := []string{"1=1"}
	var args []any
	if len(isins) > 0 {
		where = append(where, "e.isin IN ("+placeholders(len(isins))+")")
		for _, is := range isins {
			args = append(args, is)
		}
	}
	if !p.From.IsZero() {
		where = append(where, "e.com_date >= ?")
		args = append(args, p.From.String())
	}
	if !p.To.IsZero() {
		where = append(where, "e.com_date <= ?")
		args = append(args, p.To.String())
	}
	if len(p.Types) > 0 {
		where = append(where, "e.type IN ("+placeholders(len(p.Types))+")")
		for _, t := range p.Types {
			args = append(args, t)
		}
	}
	statuses := p.Statuses
	if len(statuses) == 0 {
		statuses = []string{StatusConfirmed, StatusProposed}
	}
	where = append(where, "e.status IN ("+placeholders(len(statuses))+")")
	for _, st := range statuses {
		args = append(args, st)
	}
	if p.AfterID > 0 {
		where = append(where, "e.id > ?")
		args = append(args, p.AfterID)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+eventCols+` FROM events e WHERE `+strings.Join(where, " AND ")+
		` ORDER BY e.id LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		res.Events = append(res.Events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(res.Events) > limit {
		res.Events = res.Events[:limit]
		res.NextAfterID = res.Events[limit-1].ID
	}
	return res, nil
}

// Coverage summarises what the events base holds (RF-17).
type Coverage struct {
	Revision      int64            `json:"revision"`
	Events        []CountRow       `json:"events"`         // by source, type, status
	Documents     []DocCount       `json:"documents"`      // by status
	FirstComDate  civil.Date       `json:"first_com_date"` // confirmed events
	LastComDate   civil.Date       `json:"last_com_date"`
	IndexImports  []IndexImportRow `json:"index_imports"`
	OpenProposals int64            `json:"open_proposals"`
	Orphans       int64            `json:"orphan_events"` // confirmed events whose ISIN is not in the quote base
	// UnsettledActs counts corporate acts with a refiling still open: lines
	// that `didi events dedup` would replace, or pairs it leaves for a
	// person and nobody has reviewed yet (cancelled one, or declared both
	// distinct). Until settled they may count the same distribution twice.
	UnsettledActs int64    `json:"unsettled_refiled_acts"`
	ReviewedPairs int64    `json:"reviewed_pairs"` // pairs a person declared distinct
	KnownGaps     []string `json:"known_gaps"`
}

// CountRow is one aggregate of events.
type CountRow struct {
	Source string `json:"source"`
	Type   string `json:"type"`
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

// DocCount is one aggregate of documents.
type DocCount struct {
	Source string `json:"source"`
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

// IndexImportRow is one imported IPE index.
type IndexImportRow struct {
	ImportID  int64  `json:"import_id"`
	FileName  string `json:"file_name"`
	Status    string `json:"status"`
	StartedAt string `json:"started_at"`
	Note      string `json:"note,omitempty"`
}

// EventsCoverage reports the events side of the base.
func (s *Service) EventsCoverage(ctx context.Context) (*Coverage, error) {
	rev, err := store.Revision(ctx, s.db)
	if err != nil {
		return nil, err
	}
	c := &Coverage{Revision: rev, Events: []CountRow{}, Documents: []DocCount{}, IndexImports: []IndexImportRow{},
		KnownGaps: []string{
			"Cash distributions (dividends, JCP) are structured at the CVM only since October 2022; January 2021 to September 2022 has no source in this base unless entered manually.",
			"Stock events (splits, reverse splits, bonuses) have no structured source since the 2024 FRE; they come from the price detector plus manual confirmation.",
			"Distributions of FIIs, BDRs and ETFs have no automatic source: they are in this base only if imported manually (`didi events import-csv`). Absence of events for them means 'not imported', not 'paid nothing'. Only equity ISINs are cross-checked against the CVM documents.",
		}}
	rows, err := s.db.QueryContext(ctx, `SELECT source, type, status, COUNT(*) FROM events GROUP BY source, type, status ORDER BY source, type, status`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r CountRow
		if err := rows.Scan(&r.Source, &r.Type, &r.Status, &r.Count); err != nil {
			rows.Close()
			return nil, err
		}
		c.Events = append(c.Events, r)
		if r.Status == StatusProposed {
			c.OpenProposals += r.Count
		}
	}
	rows.Close()
	rows, err = s.db.QueryContext(ctx, `SELECT source, status, COUNT(*) FROM event_documents GROUP BY source, status ORDER BY source, status`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r DocCount
		if err := rows.Scan(&r.Source, &r.Status, &r.Count); err != nil {
			rows.Close()
			return nil, err
		}
		c.Documents = append(c.Documents, r)
	}
	rows.Close()
	var first, last sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT MIN(com_date), MAX(com_date) FROM events WHERE status = 'confirmado'`).Scan(&first, &last); err != nil {
		return nil, err
	}
	if first.Valid {
		c.FirstComDate, _ = civil.Parse(first.String)
		c.LastComDate, _ = civil.Parse(last.String)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM events e WHERE e.status = 'confirmado' AND NOT EXISTS (SELECT 1 FROM instruments i WHERE i.codisi = e.isin)`).Scan(&c.Orphans); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT id, file_name, status, started_at, COALESCE(note,'') FROM imports WHERE kind = 'cvm_ipe' ORDER BY id DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r IndexImportRow
		if err := rows.Scan(&r.ImportID, &r.FileName, &r.Status, &r.StartedAt, &r.Note); err != nil {
			rows.Close()
			return nil, err
		}
		c.IndexImports = append(c.IndexImports, r)
	}
	rows.Close()
	keys, err := refileKeysWithVersions(ctx, s.db)
	if err != nil {
		return nil, err
	}
	// Documents listed by the CVM that could not be read: their distributions
	// are missing unless a later filing repeated them.
	prows, err := s.db.QueryContext(ctx, `SELECT substr(COALESCE(delivery_date, '?'), 1, 4), COUNT(*) FROM event_documents WHERE status = 'pending' GROUP BY 1 ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	var pending int64
	var byYear []string
	for prows.Next() {
		var year string
		var n int64
		if err := prows.Scan(&year, &n); err != nil {
			prows.Close()
			return nil, err
		}
		pending += n
		byYear = append(byYear, fmt.Sprintf("%d delivered in %s", n, year))
	}
	prows.Close()
	if pending > 0 {
		c.KnownGaps = append(c.KnownGaps, fmt.Sprintf(
			"%d CVM document(s) could not be read (%s; see `didi events pending`): distributions declared only in them are missing from the base, which understates distributions and event-adjusted returns around those dates.",
			pending, strings.Join(byYear, ", ")))
	}
	// What the refiling rule would do, without doing it: read-only.
	outcome, err := resolveRefilings(ctx, s.db, keys, false)
	if err != nil {
		return nil, err
	}
	reviewed, err := loadReviewed(ctx, s.db)
	if err != nil {
		return nil, err
	}
	c.ReviewedPairs = int64(len(reviewed))
	if c.UnsettledActs = int64(outcome.acts); c.UnsettledActs > 0 {
		c.KnownGaps = append(c.KnownGaps, fmt.Sprintf(
			"%d corporate act(s) have a refiling of the CVM form not yet settled, so the same distribution may be counted twice and trailing distributions and yields may be overstated. "+
				"`didi events dedup --dry-run` shows which ones the refiling rule would settle and which need a person (`didi events cancel`, or `didi events distinct` when both are real); say this when reporting yields.", c.UnsettledActs))
	}
	return c, nil
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
