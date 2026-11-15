package events

import (
	"context"
	"fmt"
	"sort"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// refileTolerancePct bounds how far a refiled value may sit from the line it
// replaces (PRD-F6 §6): 10 %. Measured on the real base, 272 refiled pairs
// differ by up to 1 %, 27 by 1–5 % and 5 by 5–10 %; beyond that the pair is
// ambiguous and is left to a person.
const refileTolerancePct = 10

// refileKey identifies a corporate act as the proventos form states it: one
// ISIN, one approval date, one com date. The payment date is not part of it
// because changing the schedule is the usual reason for refiling.
type refileKey struct {
	isin, approval, com string
}

// refileLine is one confirmed source event of a key group.
type refileLine struct {
	id, value, docID int64
	protocol         string
	version          int
	payment          string
}

// resolveRefilings applies the refiling rule (PRD-F6 §6) to each key group:
// lines of the highest form version are the survivors; every line of a lower
// version from another protocol is paired with the closest survivor within
// the tolerance, one pairing per (lower version, survivor), and cancelled
// pointing to it. Lower-version lines left unpaired stay confirmed and come
// back as suspects for manual review, unless a person already declared the
// pair distinct (MarkDistinct): reviewed pairs are never paired nor listed.
//
// With apply false nothing is written: the outcome says what would be done,
// which is how the coverage counts unsettled acts on a read-only path.
func resolveRefilings(ctx context.Context, q store.Querier, keys []refileKey, apply bool) (refileOutcome, error) {
	var out refileOutcome
	reviewed, err := loadReviewed(ctx, q)
	if err != nil {
		return out, err
	}
	seen := map[refileKey]bool{}
	for _, k := range keys {
		if seen[k] {
			continue
		}
		seen[k] = true
		before := len(out.cancelled) + len(out.suspects)
		if err := out.resolveGroup(ctx, q, k, reviewed, apply); err != nil {
			return out, err
		}
		if len(out.cancelled)+len(out.suspects) > before {
			out.acts++
		}
	}
	return out, nil
}

// refileOutcome is what resolveRefilings did, or would do.
type refileOutcome struct {
	cancelled []int64       // lines replaced by a refiling
	suspects  []NearDupPair // lower-version lines left for a person
	acts      int           // acts with at least one of the two
}

// resolveGroup settles one act.
func (out *refileOutcome) resolveGroup(ctx context.Context, q store.Querier, k refileKey, reviewed map[pairKey]bool, apply bool) error {
	{
		lines, err := loadRefileGroup(ctx, q, k)
		if err != nil {
			return err
		}
		if len(lines) < 2 {
			return nil
		}
		maxV := 0
		for _, l := range lines {
			if l.version > maxV {
				maxV = l.version
			}
		}
		var survivors, olds []refileLine
		for _, l := range lines {
			if l.version == maxV {
				survivors = append(survivors, l)
			} else {
				olds = append(olds, l)
			}
		}
		if len(olds) == 0 {
			return nil // same version under different protocols: distinct forms of the same day
		}
		// Pairings already made by earlier runs or earlier imports count
		// against the one-per-version allowance.
		claimed := map[[2]int64]bool{} // (old version, survivor id)
		ids := make([]any, len(survivors))
		for i, s := range survivors {
			ids[i] = s.id
		}
		rows, err := q.QueryContext(ctx, `SELECT e.superseded_by, d.version FROM events e JOIN event_documents d ON d.id = e.document_id
			WHERE e.status = 'cancelado' AND e.superseded_by IN (`+placeholders(len(ids))+`)`, ids...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var sid int64
			var v int
			if err := rows.Scan(&sid, &v); err != nil {
				rows.Close()
				return err
			}
			claimed[[2]int64{int64(v), sid}] = true
		}
		rows.Close()

		type pair struct {
			o, s refileLine
			rel  float64
		}
		var pairs []pair
		for _, o := range olds {
			for _, s := range survivors {
				if s.protocol == o.protocol {
					continue // same protocol: RF-13 territory
				}
				if reviewed[mkPair(o.id, s.id)] {
					continue // a person said these two are distinct distributions
				}
				pairs = append(pairs, pair{o, s, relDiff(o.value, s.value)})
			}
		}
		sort.Slice(pairs, func(i, j int) bool {
			if pairs[i].rel != pairs[j].rel {
				return pairs[i].rel < pairs[j].rel
			}
			if pairs[i].o.id != pairs[j].o.id {
				return pairs[i].o.id < pairs[j].o.id
			}
			return pairs[i].s.id < pairs[j].s.id
		})
		matched := map[int64]bool{}
		closest := map[int64]pair{}
		for _, p := range pairs {
			if _, ok := closest[p.o.id]; !ok {
				closest[p.o.id] = p
			}
			if p.rel*100 > refileTolerancePct || matched[p.o.id] || claimed[[2]int64{int64(p.o.version), p.s.id}] {
				continue
			}
			matched[p.o.id] = true
			claimed[[2]int64{int64(p.o.version), p.s.id}] = true
			reason := fmt.Sprintf("replaced by event #%d: the same act restated in form version %d under protocol %s (value %s → %s)",
				p.s.id, p.s.version, p.s.protocol, FormatValue(p.o.value), FormatValue(p.s.value))
			out.cancelled = append(out.cancelled, p.o.id)
			if !apply {
				continue
			}
			if _, err := q.ExecContext(ctx, `UPDATE events SET status = 'cancelado', superseded_by = ?, reason = ? WHERE id = ?`, p.s.id, reason, p.o.id); err != nil {
				return err
			}
			if _, err := q.ExecContext(ctx, `UPDATE events SET supersedes_id = ? WHERE id = ? AND supersedes_id IS NULL`, p.o.id, p.s.id); err != nil {
				return err
			}
			if err := logChange(ctx, q, p.o.id, "superseded", map[string]any{"status": "confirmado", "value": FormatValue(p.o.value)},
				map[string]any{"status": "cancelado", "superseded_by": p.s.id, "value": FormatValue(p.s.value)}, "refiling of the same act under a new protocol", nil); err != nil {
				return err
			}
		}
		for _, o := range olds {
			p, ok := closest[o.id]
			if matched[o.id] || !ok {
				continue
			}
			com, _ := civil.Parse(k.com)
			pay, _ := civil.Parse(o.payment)
			out.suspects = append(out.suspects, NearDupPair{
				ISIN: k.isin, ComDate: com, PaymentDate: pay,
				EventA: o.id, ValueA: FormatValue(o.value), EventB: p.s.id, ValueB: FormatValue(p.s.value),
				Note: fmt.Sprintf("same act refiled (version %d → %d) but values differ by %.1f%% or the refiled line is already taken: not paired", o.version, p.s.version, p.rel*100),
			})
		}
	}
	return nil
}

// loadRefileGroup lists the confirmed CVM lines of one act. A line's version
// is the highest form version that stated it: its own document's, or that
// of a later filing which repeated it exactly (the repeat was skipped at
// import, or cancelled as an exact duplicate by Dedup, so the line kept the
// older document but was restated by the newer one).
func loadRefileGroup(ctx context.Context, q store.Querier, k refileKey) ([]refileLine, error) {
	rows, err := q.QueryContext(ctx, `SELECT e.id, e.value, e.document_id, d.protocol, d.version, COALESCE(e.payment_date, ''),
		  COALESCE((SELECT MAX(d2.version) FROM events x JOIN event_documents d2 ON d2.id = x.document_id
		            WHERE x.superseded_by = e.id AND x.status = 'cancelado' AND x.value = e.value), 0),
		  COALESCE((SELECT MAX(d3.version) FROM event_changes c JOIN event_documents d3 ON d3.id = json_extract(c.after_json, '$.document_id')
		            WHERE c.event_id = e.id AND c.action = 'duplicate_filing'), 0)
		FROM events e JOIN event_documents d ON d.id = e.document_id
		WHERE e.isin = ? AND COALESCE(e.approval_date, '') = ? AND COALESCE(e.com_date, '') = ?
		  AND e.status = 'confirmado' AND e.source = 'cvm_ipe' AND e.value IS NOT NULL
		ORDER BY e.id`, k.isin, k.approval, k.com)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []refileLine
	for rows.Next() {
		var l refileLine
		var dupV, logV int
		if err := rows.Scan(&l.id, &l.value, &l.docID, &l.protocol, &l.version, &l.payment, &dupV, &logV); err != nil {
			return nil, err
		}
		l.version = max(l.version, dupV, logV)
		out = append(out, l)
	}
	return out, rows.Err()
}

// refileKeysWithVersions lists the acts whose confirmed CVM lines come from
// more than one form version (the only groups the rule can change).
func refileKeysWithVersions(ctx context.Context, q store.Querier) ([]refileKey, error) {
	rows, err := q.QueryContext(ctx, `SELECT e.isin, COALESCE(e.approval_date, ''), COALESCE(e.com_date, '')
		FROM events e JOIN event_documents d ON d.id = e.document_id
		WHERE e.status = 'confirmado' AND e.source = 'cvm_ipe' AND e.value IS NOT NULL
		GROUP BY 1, 2, 3 HAVING COUNT(DISTINCT d.version) > 1
		ORDER BY 1, 3, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []refileKey
	for rows.Next() {
		var k refileKey
		if err := rows.Scan(&k.isin, &k.approval, &k.com); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// relDiff is |a−b| / max(a, b) for positive scaled values.
func relDiff(a, b int64) float64 {
	d, m := a-b, a
	if d < 0 {
		d = -d
	}
	if b > m {
		m = b
	}
	if m <= 0 {
		return 0
	}
	return float64(d) / float64(m)
}
