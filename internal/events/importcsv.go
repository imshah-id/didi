package events

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// CSVImportResult summarises one manual CSV import (F6.2).
type CSVImportResult struct {
	ImportID   int64  `json:"import_id"`
	Status     string `json:"status"` // completed | noop
	FileName   string `json:"file_name"`
	SHA256     string `json:"sha256"`
	Lines      int    `json:"lines"`
	Created    int    `json:"created"`
	Duplicates int    `json:"duplicates"` // same ISIN, com date and value already confirmed
	Revision   int64  `json:"revision"`
	Note       string `json:"note,omitempty"`
}

// CSV columns. Header names are case-insensitive; either isin or codneg is
// required; value for cash events, factor (N/D) for stock events.
var csvColumns = []string{"isin", "codneg", "type", "approval_date", "com_date", "ex_date", "payment_date", "value", "factor", "note"}

// ImportCSV records confirmed manual events from a CSV file. It is the
// path for distributions the open sources do not cover (FII rendimentos,
// companies before October 2022). The whole file is validated first; one
// bad line rejects the file. Identical content is a recorded no-op.
func (s *Service) ImportCSV(ctx context.Context, path, reason string) (*CSVImportResult, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, errors.New("events: a reason is required (where the numbers come from)")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	res := &CSVImportResult{FileName: filepath.Base(abs), SHA256: sha}

	var prev int64
	err = s.db.QueryRowContext(ctx, `SELECT id FROM imports WHERE sha256 = ? AND status = 'completed' AND kind = 'manual_csv' ORDER BY id DESC LIMIT 1`, sha).Scan(&prev)
	if err == nil {
		res.Status = "noop"
		res.Note = fmt.Sprintf("identical file already imported as #%d", prev)
		res.Revision, _ = store.Revision(ctx, s.db)
		now := store.Now()
		out, err := s.db.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, finished_at, status, note)
			VALUES ('manual_csv', ?, ?, ?, ?, ?, ?, 'noop', ?)`, res.FileName, abs, sha, len(data), now, now, res.Note)
		if err != nil {
			return nil, err
		}
		res.ImportID, _ = out.LastInsertId()
		return res, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	rows, err := parseEventsCSV(data)
	if err != nil {
		return nil, err
	}
	res.Lines = len(rows)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out, err := tx.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, status, records_total)
		VALUES ('manual_csv', ?, ?, ?, ?, ?, 'failed', ?)`, res.FileName, abs, sha, len(data), store.Now(), len(rows))
	if err != nil {
		return nil, err
	}
	res.ImportID, _ = out.LastInsertId()

	var created []int64
	for _, r := range rows {
		n, err := s.csvRowToEvent(ctx, tx, r, reason)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		// Duplicate: same ISIN, com date and value already confirmed.
		var dup int64
		var valueArg any
		if IsCash(n.Type) {
			v, _ := ParseValue(n.Value)
			valueArg = v
		}
		if valueArg != nil {
			err = tx.QueryRowContext(ctx, `SELECT id FROM events WHERE isin = ? AND com_date = ? AND value = ? AND status = 'confirmado' LIMIT 1`,
				n.ISIN, n.ComDate.String(), valueArg).Scan(&dup)
		} else {
			err = tx.QueryRowContext(ctx, `SELECT id FROM events WHERE isin = ? AND com_date = ? AND factor_num = ? AND factor_den = ? AND status = 'confirmado' LIMIT 1`,
				n.ISIN, n.ComDate.String(), n.FactorNum, n.FactorDen).Scan(&dup)
		}
		if err == nil {
			res.Duplicates++
			continue
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		id, err := insertManual(ctx, tx, n, nil)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		detail, _ := json.Marshal(map[string]any{"file": res.FileName, "line": r.line, "import_id": res.ImportID, "note": r.note})
		if _, err := tx.ExecContext(ctx, `UPDATE events SET detail_json = ? WHERE id = ?`, string(detail), id); err != nil {
			return nil, err
		}
		created = append(created, id)
	}
	res.Created = len(created)

	stored, err := s.preserveManual(abs, sha)
	if err != nil {
		return nil, err
	}
	res.Revision, err = store.Revision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if res.Created > 0 {
		if res.Revision, err = store.BumpRevision(ctx, tx); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE events SET revision = ? WHERE id IN (`+placeholders(len(created))+`)`, append([]any{res.Revision}, idsToAny(created)...)...); err != nil {
			return nil, err
		}
	}
	for _, id := range created {
		if err := logChange(ctx, tx, id, "created", nil, map[string]any{"source": "manual", "file": res.FileName, "import_id": res.ImportID}, reason, &res.Revision); err != nil {
			return nil, err
		}
	}
	res.Note = fmt.Sprintf("%d lines, %d events created, %d duplicates", res.Lines, res.Created, res.Duplicates)
	if _, err := tx.ExecContext(ctx, `UPDATE imports SET finished_at = ?, status = 'completed', stored_path = ?, revision = ?, accepted = ?, duplicated = ?, note = ? WHERE id = ?`,
		store.Now(), stored, res.Revision, res.Created, res.Duplicates, res.Note, res.ImportID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	res.Status = "completed"
	return res, nil
}

func (s *Service) preserveManual(abs, sha string) (string, error) {
	if s.db.Dir == ":memory:" {
		return "", nil
	}
	dir := s.db.OriginalsPath("manual")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, sha[:16]+"_"+filepath.Base(abs))
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	return dst, copyFile(abs, dst)
}

type csvRow struct {
	line                                               int
	isin, codneg, typ, approval, com, ex, payment, val string
	factor, note                                       string
}

// parseEventsCSV reads the file with either dialect (comma or semicolon).
func parseEventsCSV(data []byte) ([]csvRow, error) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	sep := ','
	if first := strings.SplitN(text, "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		sep = ';'
	}
	cr := csv.NewReader(strings.NewReader(text))
	cr.Comma = sep
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	records, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("events: csv: %w", err)
	}
	if len(records) < 2 {
		return nil, errors.New("events: csv needs a header and at least one line")
	}
	col := map[string]int{}
	for i, h := range records[0] {
		h = strings.ToLower(strings.TrimSpace(h))
		col[h] = i
	}
	known := map[string]bool{}
	for _, c := range csvColumns {
		known[c] = true
	}
	for h := range col {
		if !known[h] {
			return nil, fmt.Errorf("events: csv: unknown column %q (accepted: %s)", h, strings.Join(csvColumns, ", "))
		}
	}
	if _, a := col["isin"]; !a {
		if _, b := col["codneg"]; !b {
			return nil, errors.New("events: csv needs an isin or codneg column")
		}
	}
	for _, need := range []string{"type", "com_date"} {
		if _, ok := col[need]; !ok {
			return nil, fmt.Errorf("events: csv needs a %s column", need)
		}
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	var rows []csvRow
	for i, rec := range records[1:] {
		if len(rec) == 1 && rec[0] == "" {
			continue
		}
		rows = append(rows, csvRow{line: i + 2, isin: get(rec, "isin"), codneg: get(rec, "codneg"), typ: get(rec, "type"),
			approval: get(rec, "approval_date"), com: get(rec, "com_date"), ex: get(rec, "ex_date"), payment: get(rec, "payment_date"),
			val: get(rec, "value"), factor: get(rec, "factor"), note: get(rec, "note")})
	}
	if len(rows) == 0 {
		return nil, errors.New("events: csv has no data lines")
	}
	return rows, nil
}

// csvRowToEvent validates a row and resolves the ISIN.
func (s *Service) csvRowToEvent(ctx context.Context, q store.Querier, r csvRow, reason string) (NewEvent, error) {
	n := NewEvent{ISIN: strings.ToUpper(r.isin), Type: strings.ToLower(r.typ), Reason: reason}
	if r.note != "" {
		n.Reason = reason + " — " + r.note
	}
	if n.ISIN == "" {
		if r.codneg == "" {
			return n, errors.New("isin or codneg is required")
		}
		isin, err := resolveISIN(ctx, q, strings.ToUpper(r.codneg))
		if err != nil {
			return n, err
		}
		n.ISIN = isin
	}
	var err error
	if n.ComDate, err = parseFlexibleDate(r.com); err != nil {
		return n, fmt.Errorf("com_date: %w", err)
	}
	if r.ex != "" {
		if n.ExDate, err = parseFlexibleDate(r.ex); err != nil {
			return n, fmt.Errorf("ex_date: %w", err)
		}
	}
	if r.payment != "" {
		if n.PaymentDate, err = parseFlexibleDate(r.payment); err != nil {
			return n, fmt.Errorf("payment_date: %w", err)
		}
	}
	if r.approval != "" {
		if n.ApprovalDate, err = parseFlexibleDate(r.approval); err != nil {
			return n, fmt.Errorf("approval_date: %w", err)
		}
	}
	if r.val != "" {
		n.Value = strings.ReplaceAll(r.val, ",", ".")
	}
	if r.factor != "" {
		a, b, ok := strings.Cut(r.factor, "/")
		num, e1 := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
		den, e2 := strconv.ParseInt(strings.TrimSpace(b), 10, 64)
		if !ok || e1 != nil || e2 != nil {
			return n, fmt.Errorf("factor must be N/D, got %q", r.factor)
		}
		n.FactorNum, n.FactorDen = num, den
	}
	return n, n.validate()
}

// resolveISIN maps a ticker to the single ISIN it carries in the base.
func resolveISIN(ctx context.Context, q store.Querier, codneg string) (string, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT codisi FROM instruments WHERE codneg = ? AND codisi <> ''`, codneg)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var isins []string
	for rows.Next() {
		var is string
		if err := rows.Scan(&is); err != nil {
			return "", err
		}
		isins = append(isins, is)
	}
	switch len(isins) {
	case 0:
		return "", fmt.Errorf("ticker %s not in the base (pass the ISIN instead)", codneg)
	case 1:
		return isins[0], nil
	default:
		return "", fmt.Errorf("ticker %s maps to several ISINs (%s); pass the ISIN", codneg, strings.Join(isins, ", "))
	}
}

// parseFlexibleDate accepts YYYY-MM-DD, AAAAMMDD and DD/MM/YYYY.
func parseFlexibleDate(s string) (civil.Date, error) {
	s = strings.TrimSpace(s)
	if len(s) == 10 && s[2] == '/' && s[5] == '/' {
		s = s[6:10] + "-" + s[3:5] + "-" + s[0:2]
	}
	return civil.Parse(s)
}

func idsToAny(ids []int64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}
