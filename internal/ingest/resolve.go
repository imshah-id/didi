package ingest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/phbpx/didi/internal/store"
)

// Decision is how a conflict is settled.
type Decision string

const (
	// AcceptIncoming replaces the stored observation with the incoming values.
	AcceptIncoming Decision = "accept_incoming"
	// KeepExisting closes the conflict leaving the stored observation as is.
	KeepExisting Decision = "keep_existing"
)

// ResolveParams selects conflicts by id or by import and applies one decision.
type ResolveParams struct {
	ConflictIDs []int64
	ImportID    int64 // all open conflicts raised by this import
	Decision    Decision
	Reason      string // required: the audit trail of why the source was overridden
}

// ResolveResult reports what changed.
type ResolveResult struct {
	Resolved int64 `json:"resolved"`
	Replaced int64 `json:"replaced"` // observations rewritten (accept_incoming only)
	Revision int64 `json:"revision"`
}

// ErrStaleConflict means the stored observation no longer matches what the
// conflict recorded as "existing"; the user must look again before deciding.
var ErrStaleConflict = errors.New("ingest: stored observation changed since the conflict was detected")

// Resolve applies a decision to open conflicts in one transaction and bumps
// the revision if any observation changed.
func (im *Importer) Resolve(ctx context.Context, p ResolveParams) (*ResolveResult, error) {
	if p.Decision != AcceptIncoming && p.Decision != KeepExisting {
		return nil, fmt.Errorf("ingest: unknown decision %q", p.Decision)
	}
	if strings.TrimSpace(p.Reason) == "" {
		return nil, errors.New("ingest: a reason is required to resolve conflicts")
	}
	if len(p.ConflictIDs) == 0 && p.ImportID == 0 {
		return nil, errors.New("ingest: select conflicts by id or by import")
	}

	tx, err := im.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	ids, err := selectOpen(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	res := &ResolveResult{}
	touched := make([]string, 0, len(ids))
	for _, id := range ids {
		replaced, iid, err := resolveOne(ctx, tx, id, p)
		if err != nil {
			return nil, fmt.Errorf("conflict #%d: %w", id, err)
		}
		res.Resolved++
		if replaced {
			res.Replaced++
			touched = append(touched, fmt.Sprint(iid))
		}
	}

	res.Revision, err = store.Revision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if res.Replaced > 0 {
		if res.Revision, err = store.BumpRevision(ctx, tx); err != nil {
			return nil, err
		}
		if err := refreshInstruments(ctx, tx, strings.Join(touched, ",")); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE conflicts SET revision = ? WHERE id IN (`+placeholders(len(ids))+`) AND resolution = 'accept_incoming'`,
			append([]any{res.Revision}, toAny(ids)...)...); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return res, nil
}

func selectOpen(ctx context.Context, tx *sql.Tx, p ResolveParams) ([]int64, error) {
	var rows *sql.Rows
	var err error
	if len(p.ConflictIDs) > 0 {
		rows, err = tx.QueryContext(ctx,
			`SELECT id FROM conflicts WHERE resolved_at IS NULL AND id IN (`+placeholders(len(p.ConflictIDs))+`) ORDER BY id`,
			toAny(p.ConflictIDs)...)
	} else {
		rows, err = tx.QueryContext(ctx,
			`SELECT id FROM conflicts WHERE resolved_at IS NULL AND import_id = ? ORDER BY id`, p.ImportID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(p.ConflictIDs) > 0 && len(ids) != len(p.ConflictIDs) {
		return nil, fmt.Errorf("ingest: %d of %d conflicts are not open", len(p.ConflictIDs)-len(ids), len(p.ConflictIDs))
	}
	return ids, nil
}

// resolveOne settles a single conflict. It returns whether the observation
// was rewritten and the instrument it belongs to.
func resolveOne(ctx context.Context, tx *sql.Tx, id int64, p ResolveParams) (bool, int64, error) {
	var iid, importID, lineNo int64
	var date, existingJSON, incomingJSON string
	err := tx.QueryRowContext(ctx, `
		SELECT instrument_id, trade_date, import_id, line_no, existing_json, incoming_json
		FROM conflicts WHERE id = ?`, id).Scan(&iid, &date, &importID, &lineNo, &existingJSON, &incomingJSON)
	if err != nil {
		return false, 0, err
	}

	replaced := false
	if p.Decision == AcceptIncoming {
		// Guard: the row we are about to overwrite must still be the one the
		// conflict was raised against.
		var current string
		err := tx.QueryRowContext(ctx, `SELECT `+jsonObject("o")+` FROM observations o WHERE instrument_id = ? AND trade_date = ?`,
			iid, date).Scan(&current)
		if err != nil {
			return false, 0, err
		}
		if !jsonEqual(current, existingJSON) {
			return false, 0, ErrStaleConflict
		}
		var v Values
		if err := json.Unmarshal([]byte(incomingJSON), &v); err != nil {
			return false, 0, fmt.Errorf("decode incoming values: %w", err)
		}
		sets := make([]string, len(valueColumns))
		for i, c := range valueColumns {
			sets[i] = c + " = ?"
		}
		args := append(v.args(), importID, lineNo, iid, date)
		if _, err := tx.ExecContext(ctx, `UPDATE observations SET `+strings.Join(sets, ", ")+`, import_id = ?, line_no = ? WHERE instrument_id = ? AND trade_date = ?`, args...); err != nil {
			return false, 0, err
		}
		replaced = true
	}

	if _, err := tx.ExecContext(ctx, `UPDATE conflicts SET resolved_at = ?, resolution = ?, reason = ? WHERE id = ?`,
		store.Now(), string(p.Decision), p.Reason, id); err != nil {
		return false, 0, err
	}
	return replaced, iid, nil
}

func jsonEqual(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return a == b
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return string(xa) == string(ya)
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func toAny(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}
