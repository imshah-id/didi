package events

import (
	"context"
	"fmt"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// DedupResult reports a Dedup pass.
type DedupResult struct {
	Groups    int           `json:"duplicate_groups"`
	Cancelled int           `json:"cancelled"`
	Revision  int64         `json:"revision"`
	Suspects  []NearDupPair `json:"near_duplicates"` // same ISIN/com/payment, values within 0.01%: left for a person
}

// NearDupPair is two confirmed events that are probably the same one with a
// corrected value; Dedup never decides these.
type NearDupPair struct {
	ISIN        string     `json:"isin"`
	ComDate     civil.Date `json:"com_date"`
	PaymentDate civil.Date `json:"payment_date"`
	EventA      int64      `json:"event_a"`
	ValueA      string     `json:"value_a"`
	EventB      int64      `json:"event_b"`
	ValueB      string     `json:"value_b"`
}

// Dedup cancels exact duplicates among confirmed source events (same ISIN,
// com date and gross value from different documents), keeping the earliest,
// and lists near-duplicates for manual review. It exists to clean bases
// loaded before the import learned to skip repeated filings.
func (s *Service) Dedup(ctx context.Context) (*DedupResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res := &DedupResult{Suspects: []NearDupPair{}}

	rows, err := tx.QueryContext(ctx, `
		SELECT isin, COALESCE(com_date,''), value, MIN(id), COUNT(*)
		FROM events WHERE status = 'confirmado' AND document_id IS NOT NULL AND value IS NOT NULL
		GROUP BY isin, com_date, value HAVING COUNT(*) > 1`)
	if err != nil {
		return nil, err
	}
	type grp struct {
		isin, com string
		value     int64
		keep      int64
	}
	var groups []grp
	for rows.Next() {
		var g grp
		var n int
		if err := rows.Scan(&g.isin, &g.com, &g.value, &g.keep, &n); err != nil {
			rows.Close()
			return nil, err
		}
		groups = append(groups, g)
	}
	rows.Close()
	res.Groups = len(groups)

	for _, g := range groups {
		ids, err := tx.QueryContext(ctx, `SELECT id FROM events WHERE isin = ? AND COALESCE(com_date,'') = ? AND value = ? AND status = 'confirmado' AND document_id IS NOT NULL AND id <> ?`,
			g.isin, g.com, g.value, g.keep)
		if err != nil {
			return nil, err
		}
		var dups []int64
		for ids.Next() {
			var id int64
			if err := ids.Scan(&id); err != nil {
				ids.Close()
				return nil, err
			}
			dups = append(dups, id)
		}
		ids.Close()
		for _, id := range dups {
			if _, err := tx.ExecContext(ctx, `UPDATE events SET status = 'cancelado', superseded_by = ?, reason = ? WHERE id = ?`,
				g.keep, fmt.Sprintf("duplicate of event #%d (same ISIN, com date and value in another filing)", g.keep), id); err != nil {
				return nil, err
			}
			if err := logChange(ctx, tx, id, "cancelled", map[string]any{"status": "confirmado"}, map[string]any{"status": "cancelado", "superseded_by": g.keep}, "duplicate filing", nil); err != nil {
				return nil, err
			}
			res.Cancelled++
		}
	}

	// Near-duplicates: same ISIN, com date and payment date, values within
	// 0.01% but not equal.
	near, err := tx.QueryContext(ctx, `
		SELECT a.isin, a.com_date, COALESCE(a.payment_date,''), a.id, a.value, b.id, b.value
		FROM events a JOIN events b ON a.isin = b.isin AND a.com_date = b.com_date
		  AND COALESCE(a.payment_date,'') = COALESCE(b.payment_date,'') AND a.id < b.id
		WHERE a.status = 'confirmado' AND b.status = 'confirmado' AND a.value IS NOT NULL AND b.value IS NOT NULL
		  AND a.value <> b.value AND ABS(a.value - b.value) * 10000 <= MAX(a.value, b.value)
		ORDER BY a.isin, a.com_date`)
	if err != nil {
		return nil, err
	}
	for near.Next() {
		var p NearDupPair
		var com, pay string
		var va, vb int64
		if err := near.Scan(&p.ISIN, &com, &pay, &p.EventA, &va, &p.EventB, &vb); err != nil {
			near.Close()
			return nil, err
		}
		p.ComDate, _ = civil.Parse(com)
		p.PaymentDate, _ = civil.Parse(pay)
		p.ValueA, p.ValueB = FormatValue(va), FormatValue(vb)
		res.Suspects = append(res.Suspects, p)
	}
	near.Close()

	res.Revision, err = store.Revision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if res.Cancelled > 0 {
		if res.Revision, err = store.BumpRevision(ctx, tx); err != nil {
			return nil, err
		}
	}
	return res, tx.Commit()
}
