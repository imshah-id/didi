package portfolio

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,40}$`)

// farFuture makes a replay cover every recorded movement (validation).
var farFuture = civil.Of(9999, 12, 31)

// CreatePortfolio records a new named portfolio.
func (s *Service) CreatePortfolio(ctx context.Context, name, description string) (*Portfolio, error) {
	name = strings.TrimSpace(name)
	if !nameRe.MatchString(name) {
		return nil, fmt.Errorf("portfolio: name %q must be 1–40 letters, digits, '.', '_' or '-'", name)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM portfolios WHERE name = ?`, name).Scan(&exists); err != nil {
		return nil, err
	}
	if exists > 0 {
		return nil, fmt.Errorf("portfolio: %q already exists", name)
	}
	p, err := insertPortfolio(ctx, tx, name, description)
	if err != nil {
		return nil, err
	}
	if _, err := store.BumpRevision(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &p, nil
}

func insertPortfolio(ctx context.Context, q store.Querier, name, description string) (Portfolio, error) {
	now := store.Now()
	out, err := q.ExecContext(ctx, `INSERT INTO portfolios(name, description, currency, created_at) VALUES (?, ?, 'R$', ?)`, name, strings.TrimSpace(description), now)
	if err != nil {
		return Portfolio{}, err
	}
	id, _ := out.LastInsertId()
	return Portfolio{ID: id, Name: name, Description: strings.TrimSpace(description), Currency: "R$", CreatedAt: now}, nil
}

// ensurePortfolio loads a portfolio by name; the default one is created on
// first use, any other must exist. created reports whether it was created.
func ensurePortfolio(ctx context.Context, q store.Querier, name string) (p Portfolio, created bool, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = DefaultPortfolio
	}
	p, err = loadPortfolio(ctx, q, name)
	if err == nil {
		return p, false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return p, false, err
	}
	if name != DefaultPortfolio {
		return p, false, err
	}
	p, err = insertPortfolio(ctx, q, name, "Carteira padrão")
	return p, true, err
}

func loadPortfolio(ctx context.Context, q store.Querier, name string) (Portfolio, error) {
	var p Portfolio
	var first, last sql.NullString
	err := q.QueryRowContext(ctx, `SELECT p.id, p.name, p.description, p.currency, p.created_at,
			(SELECT COUNT(*) FROM movements m WHERE m.portfolio_id = p.id AND m.status = 'ativo'),
			(SELECT MIN(trade_date) FROM movements m WHERE m.portfolio_id = p.id AND m.status = 'ativo'),
			(SELECT MAX(trade_date) FROM movements m WHERE m.portfolio_id = p.id AND m.status = 'ativo')
		FROM portfolios p WHERE p.name = ?`, name).Scan(&p.ID, &p.Name, &p.Description, &p.Currency, &p.CreatedAt, &p.Movements, &first, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return p, fmt.Errorf("%w: %q (didi portfolio create %s)", ErrNotFound, name, name)
	}
	p.FirstDate, p.LastDate = first.String, last.String
	return p, err
}

// ErrNotFound is returned for a portfolio name that does not exist.
var ErrNotFound = errors.New("portfolio: no such portfolio")

// PortfoliosResult answers ListPortfolios.
type PortfoliosResult struct {
	Revision   int64       `json:"revision"`
	Portfolios []Portfolio `json:"portfolios"`
}

// ListPortfolios lists every portfolio with its movement count.
func (s *Service) ListPortfolios(ctx context.Context) (*PortfoliosResult, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM portfolios ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := &PortfoliosResult{Portfolios: []Portfolio{}}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, n := range names {
		p, err := loadPortfolio(ctx, s.db, n)
		if err != nil {
			return nil, err
		}
		res.Portfolios = append(res.Portfolios, p)
	}
	res.Revision, err = store.Revision(ctx, s.db)
	return res, err
}

// Add records one movement. The whole book is replayed inside the
// transaction, so a sale above the position (on any date, including later
// ones) is rejected and nothing is written.
func (s *Service) Add(ctx context.Context, n NewMovement) (*Movement, error) {
	if err := n.validate(); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	p, _, err := ensurePortfolio(ctx, tx, n.Portfolio)
	if err != nil {
		return nil, err
	}
	if err := resolveInstrument(ctx, tx, &n); err != nil {
		return nil, err
	}
	id, err := insertMovement(ctx, tx, p.ID, n, SourceManual, nil, nil)
	if err != nil {
		return nil, err
	}
	if _, err := replay(ctx, tx, p.ID, farFuture); err != nil {
		return nil, err
	}
	rev, err := store.BumpRevision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE movements SET revision = ? WHERE id = ?`, rev, id); err != nil {
		return nil, err
	}
	if err := logChange(ctx, tx, id, "created", nil, n, n.Reason, rev); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	m, err := getMovement(ctx, s.db, id)
	return &m, err
}

func insertMovement(ctx context.Context, q store.Querier, pid int64, n NewMovement, source string, importID, lineNo *int64) (int64, error) {
	var qty, price, value, eventID any
	if hasQuantity(n.Type) {
		qty = n.Quantity
	}
	if hasPrice(n.Type) {
		price = int64(n.Price)
	}
	if hasValue(n.Type) {
		value = int64(n.Value)
	}
	if n.Type == TypeFractionSale {
		eventID = n.EventID
	}
	var imp, line any
	if importID != nil {
		imp = *importID
	}
	if lineNo != nil {
		line = *lineNo
	}
	out, err := q.ExecContext(ctx, `INSERT INTO movements(portfolio_id, type, trade_date, isin, codneg, quantity, price, fees, value, event_id,
			account, note, source, import_id, line_no, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'ativo', ?)`,
		pid, n.Type, n.TradeDate.String(), strOrNil(n.ISIN), strOrNil(n.CodNeg), qty, price, int64(n.Fees), value, eventID,
		strings.TrimSpace(n.Account), strings.TrimSpace(n.Note), source, imp, line, store.Now())
	if err != nil {
		return 0, err
	}
	return out.LastInsertId()
}

// Cancel marks a movement as cancelled (nothing is deleted). The book is
// replayed without it: if a later sale would then exceed the position, the
// cancellation is refused.
func (s *Service) Cancel(ctx context.Context, id int64, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("portfolio: a reason is required to cancel")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	m, err := getMovement(ctx, tx, id)
	if err != nil {
		return err
	}
	if m.Status != StatusActive {
		return fmt.Errorf("portfolio: movement #%d is already %s", id, m.Status)
	}
	rev, err := store.BumpRevision(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE movements SET status = 'cancelado', reason = ?, cancelled_at = ?, revision = ? WHERE id = ?`,
		strings.TrimSpace(reason), store.Now(), rev, id); err != nil {
		return err
	}
	if _, err := replay(ctx, tx, m.PortfolioID, farFuture); err != nil {
		return fmt.Errorf("cancelling #%d would break the book: %w", id, err)
	}
	after := m
	after.Status = StatusCancelled
	after.Reason = reason
	if err := logChange(ctx, tx, id, "cancelled", m, after, reason, rev); err != nil {
		return err
	}
	return tx.Commit()
}

// MovementsParams filter the raw list of movements.
type MovementsParams struct {
	Portfolio string
	From, To  civil.Date
	All       bool // include cancelled
}

// MovementsResult answers Movements.
type MovementsResult struct {
	Revision  int64      `json:"revision"`
	Portfolio Portfolio  `json:"portfolio"`
	Movements []Movement `json:"movements"`
}

// Movements lists the recorded movements, oldest first.
func (s *Service) Movements(ctx context.Context, p MovementsParams) (*MovementsResult, error) {
	pf, err := loadPortfolio(ctx, s.db, orDefault(p.Portfolio))
	if err != nil {
		return nil, err
	}
	where := `m.portfolio_id = ?`
	args := []any{pf.ID}
	if !p.All {
		where += ` AND m.status = 'ativo'`
	}
	if !p.From.IsZero() {
		where += ` AND m.trade_date >= ?`
		args = append(args, p.From.String())
	}
	if !p.To.IsZero() {
		where += ` AND m.trade_date <= ?`
		args = append(args, p.To.String())
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+movementCols+` FROM movements m WHERE `+where+` ORDER BY m.trade_date, m.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := &MovementsResult{Portfolio: pf, Movements: []Movement{}}
	for rows.Next() {
		m, err := scanMovement(rows)
		if err != nil {
			return nil, err
		}
		res.Movements = append(res.Movements, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	res.Revision, err = store.Revision(ctx, s.db)
	return res, err
}

func orDefault(name string) string {
	if strings.TrimSpace(name) == "" {
		return DefaultPortfolio
	}
	return strings.TrimSpace(name)
}
