package portfolio

import (
	"context"
	"database/sql"

	"github.com/phbpx/didi/internal/types/civil"
)

// BookSummary is the portfolio block of `didi status` and get_coverage
// (PRD-F11 RF-41): counts and dates only, never values.
type BookSummary struct {
	Portfolios int64      `json:"portfolios"`
	Movements  int64      `json:"movements"` // active
	Cancelled  int64      `json:"cancelled"`
	FirstDate  civil.Date `json:"first_date"`
	LastDate   civil.Date `json:"last_date"`
	Note       string     `json:"note"`
}

// Summary counts the book.
func (s *Service) Summary(ctx context.Context) (*BookSummary, error) {
	out := &BookSummary{Note: "counts only; positions and values are available through the portfolio commands/tools and are personal data"}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM portfolios`).Scan(&out.Portfolios); err != nil {
		return nil, err
	}
	var first, last sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(status = 'ativo'), 0), COALESCE(SUM(status = 'cancelado'), 0),
		MIN(CASE WHEN status = 'ativo' THEN trade_date END), MAX(CASE WHEN status = 'ativo' THEN trade_date END) FROM movements`).
		Scan(&out.Movements, &out.Cancelled, &first, &last); err != nil {
		return nil, err
	}
	if first.Valid {
		out.FirstDate, _ = civil.Parse(first.String)
		out.LastDate, _ = civil.Parse(last.String)
	}
	return out, nil
}
