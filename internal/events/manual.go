package events

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

var isinRe = regexp.MustCompile(`^BR[A-Z0-9]{10}$`)

// NewEvent describes a manual event (RF-15).
type NewEvent struct {
	ISIN         string
	Type         string
	ApprovalDate civil.Date
	ComDate      civil.Date
	ExDate       civil.Date // optional; derived from the base calendar when zero
	PaymentDate  civil.Date
	Value        string // cash events: gross per unit, decimal text
	FactorNum    int64  // stock events: new quantity = old * num / den
	FactorDen    int64
	Reason       string
}

func (n NewEvent) validate() error {
	if !isinRe.MatchString(n.ISIN) {
		return fmt.Errorf("events: invalid ISIN %q", n.ISIN)
	}
	if !IsCash(n.Type) && !IsStock(n.Type) {
		return fmt.Errorf("events: unknown type %q", n.Type)
	}
	if n.ComDate.IsZero() {
		return errors.New("events: com date (last day with rights) is required")
	}
	if strings.TrimSpace(n.Reason) == "" {
		return errors.New("events: a reason is required")
	}
	if IsCash(n.Type) {
		v, err := ParseValue(n.Value)
		if err != nil || v <= 0 {
			return fmt.Errorf("events: cash event needs a positive value: %v", err)
		}
	} else if n.FactorNum <= 0 || n.FactorDen <= 0 {
		return errors.New("events: stock event needs factor num/den > 0 (new quantity = old * num / den)")
	}
	return nil
}

// Add records a confirmed manual event.
func (s *Service) Add(ctx context.Context, n NewEvent) (*Event, error) {
	if err := n.validate(); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	id, err := insertManual(ctx, tx, n, nil)
	if err != nil {
		return nil, err
	}
	rev, err := store.BumpRevision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET revision = ? WHERE id = ?`, rev, id); err != nil {
		return nil, err
	}
	if err := logChange(ctx, tx, id, "created", nil, n, n.Reason, &rev); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	e, err := getEvent(ctx, s.db, id)
	return &e, err
}

func insertManual(ctx context.Context, tx store.Querier, n NewEvent, supersedes *int64) (int64, error) {
	ex := n.ExDate
	derived := false
	if ex.IsZero() {
		var err error
		if ex, err = deriveExDate(ctx, tx, n.ComDate); err != nil {
			return 0, err
		}
		derived = !ex.IsZero()
	}
	var value, fnum, fden any
	if IsCash(n.Type) {
		v, _ := ParseValue(n.Value)
		value = v
	} else {
		fnum, fden = n.FactorNum, n.FactorDen
	}
	var sup any
	if supersedes != nil {
		sup = *supersedes
	}
	out, err := tx.ExecContext(ctx, `INSERT INTO events(isin, type, approval_date, com_date, ex_date, ex_date_derived, payment_date, value, currency,
			factor_num, factor_den, status, source, supersedes_id, reason, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'R$', ?, ?, 'confirmado', 'manual', ?, ?, ?)`,
		n.ISIN, n.Type, dateOrNil(n.ApprovalDate), n.ComDate.String(), dateOrNil(ex), boolInt(derived), dateOrNil(n.PaymentDate),
		value, fnum, fden, sup, n.Reason, store.Now())
	if err != nil {
		return 0, err
	}
	return out.LastInsertId()
}

// Change holds optional corrections applied when confirming a proposal.
type Change struct {
	Type      string
	FactorNum int64
	FactorDen int64
	ExDate    civil.Date
	ComDate   civil.Date
	Reason    string
}

// Confirm turns a proposal into a confirmed event (RF-15). The event keeps
// its detector evidence but its source becomes "manual", because a person
// vouched for it.
func (s *Service) Confirm(ctx context.Context, id int64, c Change) (*Event, error) {
	if strings.TrimSpace(c.Reason) == "" {
		return nil, errors.New("events: a reason is required to confirm")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	before, err := getEvent(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if before.Status != StatusProposed {
		return nil, fmt.Errorf("events: event #%d is %s, only proposals can be confirmed", id, before.Status)
	}
	typ := before.Type
	if c.Type != "" {
		typ = c.Type
	}
	fnum, fden := before.FactorNum, before.FactorDen
	if c.FactorNum > 0 && c.FactorDen > 0 {
		fnum, fden = &c.FactorNum, &c.FactorDen
	}
	if IsStock(typ) && (fnum == nil || fden == nil) {
		return nil, errors.New("events: stock event needs --factor num/den to be confirmed")
	}
	ex, com := before.ExDate, before.ComDate
	if !c.ExDate.IsZero() {
		ex = c.ExDate
	}
	if !c.ComDate.IsZero() {
		com = c.ComDate
	}
	rev, err := store.BumpRevision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET status = 'confirmado', source = 'manual', type = ?, factor_num = ?, factor_den = ?,
			ex_date = ?, ex_date_derived = 0, com_date = ?, reason = ?, revision = ? WHERE id = ?`,
		typ, deref(fnum), deref(fden), dateOrNil(ex), dateOrNil(com), c.Reason, rev, id); err != nil {
		return nil, err
	}
	after, err := getEvent(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := logChange(ctx, tx, id, "confirmed", before, after, c.Reason, &rev); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &after, nil
}

// Reject closes a proposal without creating an event.
func (s *Service) Reject(ctx context.Context, id int64, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("events: a reason is required to reject")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	before, err := getEvent(ctx, tx, id)
	if err != nil {
		return err
	}
	if before.Status != StatusProposed {
		return fmt.Errorf("events: event #%d is %s, only proposals can be rejected", id, before.Status)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET status = 'rejeitado', reason = ? WHERE id = ?`, reason, id); err != nil {
		return err
	}
	if err := logChange(ctx, tx, id, "rejected", map[string]any{"status": before.Status}, map[string]any{"status": "rejeitado"}, reason, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// Replace cancels a confirmed event and records a corrected manual event in
// its place, keeping both linked (RF-15: source events are never edited).
func (s *Service) Replace(ctx context.Context, oldID int64, n NewEvent) (*Event, error) {
	if err := n.validate(); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	old, err := getEvent(ctx, tx, oldID)
	if err != nil {
		return nil, err
	}
	if old.Status != StatusConfirmed {
		return nil, fmt.Errorf("events: event #%d is %s, only confirmed events can be replaced", oldID, old.Status)
	}
	newID, err := insertManual(ctx, tx, n, &oldID)
	if err != nil {
		return nil, err
	}
	rev, err := store.BumpRevision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET status = 'cancelado', superseded_by = ?, reason = ?, revision = ? WHERE id = ?`,
		newID, "replaced manually: "+n.Reason, rev, oldID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET revision = ? WHERE id = ?`, rev, newID); err != nil {
		return nil, err
	}
	if err := logChange(ctx, tx, oldID, "cancelled", old, map[string]any{"status": "cancelado", "superseded_by": newID}, n.Reason, &rev); err != nil {
		return nil, err
	}
	if err := logChange(ctx, tx, newID, "created", nil, n, n.Reason, &rev); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	e, err := getEvent(ctx, s.db, newID)
	return &e, err
}

// Cancel retires a confirmed event without replacement.
func (s *Service) Cancel(ctx context.Context, id int64, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("events: a reason is required to cancel")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	before, err := getEvent(ctx, tx, id)
	if err != nil {
		return err
	}
	if before.Status != StatusConfirmed {
		return fmt.Errorf("events: event #%d is %s, only confirmed events can be cancelled", id, before.Status)
	}
	rev, err := store.BumpRevision(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET status = 'cancelado', reason = ?, revision = ? WHERE id = ?`, reason, rev, id); err != nil {
		return err
	}
	if err := logChange(ctx, tx, id, "cancelled", map[string]any{"status": before.Status}, map[string]any{"status": "cancelado"}, reason, &rev); err != nil {
		return err
	}
	return tx.Commit()
}

func deref(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
