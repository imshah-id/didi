package query

import (
	"context"
	"database/sql"

	"github.com/phbpx/didi/internal/types/civil"
)

// Status is a one-screen health summary of the base.
type Status struct {
	Revision       int64      `json:"revision"`
	Instruments    int64      `json:"instruments"`
	Observations   int64      `json:"observations"`
	FirstDate      civil.Date `json:"first_date"`
	LastDate       civil.Date `json:"last_date"`
	Today          civil.Date `json:"today"`
	WeekdaysBehind int        `json:"weekdays_behind"` // weekdays in (last_date, today]; holidays count
	Imports        int64      `json:"imports"`
	FailedImports  int64      `json:"failed_imports"`
	LastImportAt   string     `json:"last_import_at,omitempty"`
	OpenConflicts  int64      `json:"open_conflicts"`
	Note           string     `json:"note"`
}

// Status summarises the base as of today.
func (s *Service) Status(ctx context.Context, today civil.Date) (*Status, error) {
	st := &Status{Today: today, Note: "weekdays_behind counts calendar weekdays, including exchange holidays; a value of 1 on a Monday after a normal Friday is expected until the daily file is published."}
	var err error
	if st.Revision, err = s.Revision(ctx); err != nil {
		return nil, err
	}
	var first, last sql.NullString
	if err := s.db.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM instruments), COUNT(*), MIN(trade_date), MAX(trade_date) FROM observations`).
		Scan(&st.Instruments, &st.Observations, &first, &last); err != nil {
		return nil, err
	}
	if last.Valid {
		st.FirstDate, _ = civil.Parse(first.String)
		st.LastDate, _ = civil.Parse(last.String)
		st.WeekdaysBehind = civil.WeekdaysSince(st.LastDate, today)
	}
	var lastAt sql.NullString
	if err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(status = 'failed'), 0), MAX(CASE WHEN status = 'completed' THEN finished_at END) FROM imports`).
		Scan(&st.Imports, &st.FailedImports, &lastAt); err != nil {
		return nil, err
	}
	st.LastImportAt = lastAt.String
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conflicts WHERE resolved_at IS NULL`).Scan(&st.OpenConflicts); err != nil {
		return nil, err
	}
	return st, nil
}
