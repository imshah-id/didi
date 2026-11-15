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
	Cancelled int           `json:"cancelled"`           // exact duplicates
	Refiled   int           `json:"refilings_cancelled"` // lines replaced by a refiling of the same act (PRD-F6 §6)
	Revision  int64         `json:"revision"`
	DryRun    bool          `json:"dry_run"`         // nothing was written: the counts say what a real run would do
	Suspects  []NearDupPair `json:"near_duplicates"` // what the rules do not decide: left for a person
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
	Note        string     `json:"note"`
}

// Dedup cancels exact duplicates among confirmed source events (same ISIN,
// com date and gross value from different documents), keeping the earliest;
// applies the refiling rule of PRD-F6 §6 to every act filed under more than
// one form version; and lists what neither rule decides for manual review.
// It exists to clean bases loaded before the import learned both rules, and
// is idempotent.
func (s *Service) Dedup(ctx context.Context) (*DedupResult, error) {
	return s.dedup(ctx, false)
}

// PreviewDedup runs the same rules and reports what Dedup would cancel and
// what it would leave for review, then rolls everything back: the base and
// its revision do not change.
func (s *Service) PreviewDedup(ctx context.Context) (*DedupResult, error) {
	return s.dedup(ctx, true)
}

func (s *Service) dedup(ctx context.Context, dryRun bool) (*DedupResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res := &DedupResult{Suspects: []NearDupPair{}, DryRun: dryRun}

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

	// Refilings of the same act under a new protocol (PRD-F6 §6).
	keys, err := refileKeysWithVersions(ctx, tx)
	if err != nil {
		return nil, err
	}
	refiled, suspects, err := resolveRefilings(ctx, tx, keys)
	if err != nil {
		return nil, err
	}
	res.Refiled = len(refiled)
	res.Suspects = append(res.Suspects, suspects...)
	listed := map[[2]int64]bool{}
	for _, p := range suspects {
		listed[[2]int64{p.EventA, p.EventB}] = true
	}

	// Near-duplicates the refiling rule cannot see (same form version, or no
	// document): same ISIN, com date and payment date, values within 0.01%
	// but not equal.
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
		if listed[[2]int64{p.EventA, p.EventB}] {
			continue
		}
		p.ComDate, _ = civil.Parse(com)
		p.PaymentDate, _ = civil.Parse(pay)
		p.ValueA, p.ValueB = FormatValue(va), FormatValue(vb)
		p.Note = "same ISIN, com and payment dates, values within 0.01%: same form version or no document, so the refiling rule does not apply"
		res.Suspects = append(res.Suspects, p)
	}
	near.Close()

	res.Revision, err = store.Revision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if dryRun {
		return res, nil // the deferred rollback discards the cancellations
	}
	if res.Cancelled > 0 || res.Refiled > 0 {
		if res.Revision, err = store.BumpRevision(ctx, tx); err != nil {
			return nil, err
		}
		if len(refiled) > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE events SET revision = ? WHERE id IN (`+placeholders(len(refiled))+`)`,
				append([]any{res.Revision}, idsToAny(refiled)...)...); err != nil {
				return nil, err
			}
		}
	}
	return res, tx.Commit()
}
