package events

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/phbpx/didi/internal/store"
)

// A person can settle a pair the refiling rule does not decide in two ways:
// cancel one of the events (Cancel), or declare that both are distinct
// distributions (MarkDistinct). The second leaves the events untouched and is
// recorded in the audit trail of the pair's lower id; Dedup, the refiling
// rule and the coverage stop treating the pair as unsettled (PRD-F6 §14).
const (
	actionDistinct  = "reviewed_distinct"
	actionWithdrawn = "review_withdrawn"
)

// pairKey is an unordered pair of event ids.
type pairKey [2]int64

func mkPair(a, b int64) pairKey {
	if a > b {
		a, b = b, a
	}
	return pairKey{a, b}
}

// loadReviewed returns the pairs declared distinct and not withdrawn since.
func loadReviewed(ctx context.Context, q store.Querier) (map[pairKey]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT event_id, action, COALESCE(json_extract(after_json, '$.distinct_from'), 0)
		FROM event_changes WHERE action IN (?, ?) ORDER BY id`, actionDistinct, actionWithdrawn)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[pairKey]bool{}
	for rows.Next() {
		var id, other int64
		var action string
		if err := rows.Scan(&id, &action, &other); err != nil {
			return nil, err
		}
		if action == actionDistinct {
			out[mkPair(id, other)] = true
		} else {
			delete(out, mkPair(id, other))
		}
	}
	return out, rows.Err()
}

// MarkDistinct records that two confirmed events of the same ISIN were
// reviewed by a person and are distinct distributions, not a refiling of one
// another. Neither event changes.
func (s *Service) MarkDistinct(ctx context.Context, a, b int64, reason string) error {
	return s.review(ctx, a, b, reason, false)
}

// WithdrawDistinct undoes MarkDistinct: the pair goes back to being whatever
// the rules make of it.
func (s *Service) WithdrawDistinct(ctx context.Context, a, b int64, reason string) error {
	return s.review(ctx, a, b, reason, true)
}

func (s *Service) review(ctx context.Context, a, b int64, reason string, withdraw bool) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("events: a reason is required to record a review")
	}
	if a == b {
		return errors.New("events: a pair needs two different events")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ea, err := getEvent(ctx, tx, a)
	if err != nil {
		return err
	}
	eb, err := getEvent(ctx, tx, b)
	if err != nil {
		return err
	}
	if ea.ISIN != eb.ISIN {
		return fmt.Errorf("events: #%d (%s) and #%d (%s) are of different ISINs; there is nothing to tell apart", a, ea.ISIN, b, eb.ISIN)
	}
	reviewed, err := loadReviewed(ctx, tx)
	if err != nil {
		return err
	}
	k := mkPair(a, b)
	action := actionDistinct
	switch {
	case withdraw && !reviewed[k]:
		return fmt.Errorf("events: #%d and #%d are not marked as distinct", a, b)
	case withdraw:
		action = actionWithdrawn
	case reviewed[k]:
		return fmt.Errorf("events: #%d and #%d are already marked as distinct", a, b)
	case ea.Status != StatusConfirmed || eb.Status != StatusConfirmed:
		return fmt.Errorf("events: only two confirmed events can be marked as distinct (#%d is %s, #%d is %s)", a, ea.Status, b, eb.Status)
	}
	rev, err := store.BumpRevision(ctx, tx)
	if err != nil {
		return err
	}
	if err := logChange(ctx, tx, k[0], action, nil, map[string]any{"distinct_from": k[1]}, reason, &rev); err != nil {
		return err
	}
	return tx.Commit()
}
