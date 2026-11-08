package portfolio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// CSVImportResult summarises one movements import (RF-31).
type CSVImportResult struct {
	ImportID   int64  `json:"import_id"`
	Status     string `json:"status"` // completed | noop
	FileName   string `json:"file_name"`
	SHA256     string `json:"sha256"`
	Portfolio  string `json:"portfolio"`
	Lines      int    `json:"lines"`
	Created    int    `json:"created"`
	Duplicates int    `json:"duplicates"` // same portfolio, date, type, ISIN, quantity, price and value already recorded
	Revision   int64  `json:"revision"`
	Note       string `json:"note,omitempty"`
}

// CSV columns of the Didi format (PRD-F11 §6.2). Header names are
// case-insensitive; either isin or codneg identifies the instrument.
var csvColumns = []string{"date", "type", "isin", "codneg", "quantity", "price", "fees", "value", "account", "note", "event_id"}

const importKind = "portfolio_csv"

// ImportCSV records movements from a CSV file into a portfolio. The whole
// file is parsed and validated first, then written in one transaction and
// replayed: one bad line, or a sale above the position, rejects the file.
// Identical content is a recorded no-op. Lines equal to a movement already
// in the base (same portfolio, date, type, ISIN, quantity, price, value) are
// counted as duplicates and skipped; two equal lines inside the same file
// are both recorded (two fills of the same order).
func (s *Service) ImportCSV(ctx context.Context, portfolioName, path, reason string) (*CSVImportResult, error) {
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
	res := &CSVImportResult{FileName: filepath.Base(abs), SHA256: sha, Portfolio: orDefault(portfolioName)}

	var prev int64
	err = s.db.QueryRowContext(ctx, `SELECT id FROM imports WHERE sha256 = ? AND status = 'completed' AND kind = ? ORDER BY id DESC LIMIT 1`, sha, importKind).Scan(&prev)
	if err == nil {
		res.Status = "noop"
		res.Note = fmt.Sprintf("identical file already imported as #%d", prev)
		res.Revision, _ = store.Revision(ctx, s.db)
		now := store.Now()
		out, err := s.db.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, finished_at, status, note)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'noop', ?)`, importKind, res.FileName, abs, sha, len(data), now, now, res.Note)
		if err != nil {
			return nil, err
		}
		res.ImportID, _ = out.LastInsertId()
		return res, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	rows, err := parseMovementsCSV(data)
	if err != nil {
		return nil, err
	}
	res.Lines = len(rows)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	pf, _, err := ensurePortfolio(ctx, tx, portfolioName)
	if err != nil {
		return nil, err
	}
	out, err := tx.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, status, records_total)
		VALUES (?, ?, ?, ?, ?, ?, 'failed', ?)`, importKind, res.FileName, abs, sha, len(data), store.Now(), len(rows))
	if err != nil {
		return nil, err
	}
	res.ImportID, _ = out.LastInsertId()

	var created []int64
	for _, r := range rows {
		n, err := r.toMovement(pf.Name)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		if err := resolveInstrument(ctx, tx, &n); err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		dup, err := isDuplicate(ctx, tx, pf.ID, res.ImportID, n)
		if err != nil {
			return nil, err
		}
		if dup {
			res.Duplicates++
			continue
		}
		line := int64(r.line)
		id, err := insertMovement(ctx, tx, pf.ID, n, SourceCSV, &res.ImportID, &line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		created = append(created, id)
	}
	res.Created = len(created)
	if _, err := replay(ctx, tx, pf.ID, farFuture); err != nil {
		return nil, err
	}

	stored, err := s.preserve(abs, sha)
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
		args := []any{res.Revision}
		for _, id := range created {
			args = append(args, id)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE movements SET revision = ? WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(created)), ",")+`)`, args...); err != nil {
			return nil, err
		}
	}
	for _, id := range created {
		if err := logChange(ctx, tx, id, "created", nil, map[string]any{"source": SourceCSV, "file": res.FileName, "import_id": res.ImportID}, reason, res.Revision); err != nil {
			return nil, err
		}
	}
	res.Note = fmt.Sprintf("%d lines, %d movements created, %d duplicates", res.Lines, res.Created, res.Duplicates)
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

// isDuplicate reports whether an equal active movement already exists from
// outside this import (equal lines inside one file are both recorded).
func isDuplicate(ctx context.Context, q store.Querier, pid, importID int64, n NewMovement) (bool, error) {
	var c int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM movements WHERE portfolio_id = ? AND status = 'ativo' AND COALESCE(import_id, 0) <> ? AND type = ? AND trade_date = ?
		AND COALESCE(isin,'') = ? AND COALESCE(quantity,0) = ? AND COALESCE(price,0) = ? AND COALESCE(value,0) = ?`,
		pid, importID, n.Type, n.TradeDate.String(), n.ISIN, n.Quantity, int64(n.Price), int64(n.Value)).Scan(&c)
	return c > 0, err
}

func (s *Service) preserve(abs, sha string) (string, error) {
	if s.db.Dir == ":memory:" {
		return "", nil
	}
	dir := s.db.OriginalsPath("portfolio")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, sha[:16]+"_"+filepath.Base(abs))
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	in, err := os.Open(abs)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dst, os.Rename(tmp, dst)
}

type csvRow struct {
	line int
	v    map[string]string
}

// toMovement validates a row in isolation.
func (r csvRow) toMovement(portfolio string) (NewMovement, error) {
	n := NewMovement{Portfolio: portfolio, Type: r.v["type"], ISIN: r.v["isin"], CodNeg: r.v["codneg"], Account: r.v["account"], Note: r.v["note"]}
	var err error
	if n.TradeDate, err = parseFlexibleDate(r.v["date"]); err != nil {
		return n, fmt.Errorf("date: %w", err)
	}
	if s := r.v["quantity"]; s != "" {
		if n.Quantity, err = strconv.ParseInt(strings.TrimSpace(s), 10, 64); err != nil {
			return n, fmt.Errorf("quantity %q is not a whole number", s)
		}
	}
	if s := r.v["price"]; s != "" {
		if n.Price, err = parseMoney(s); err != nil {
			return n, fmt.Errorf("price: %w", err)
		}
	}
	if s := r.v["fees"]; s != "" {
		if n.Fees, err = parseMoney(s); err != nil {
			return n, fmt.Errorf("fees: %w", err)
		}
	}
	if s := r.v["value"]; s != "" {
		if n.Value, err = parseMoney(s); err != nil {
			return n, fmt.Errorf("value: %w", err)
		}
	}
	if s := r.v["event_id"]; s != "" {
		if n.EventID, err = strconv.ParseInt(strings.TrimSpace(s), 10, 64); err != nil {
			return n, fmt.Errorf("event_id %q is not a number", s)
		}
	}
	// value is informative for quantity × price types (the extract may carry it)
	if hasPrice(n.Type) || n.Type == TypeTransferOut {
		n.Value = 0
	}
	return n, n.validate()
}

// parseMovementsCSV reads the file with either dialect (comma or semicolon).
func parseMovementsCSV(data []byte) ([]csvRow, error) {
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
		return nil, fmt.Errorf("portfolio: csv: %w", err)
	}
	if len(records) < 2 {
		return nil, errors.New("portfolio: csv needs a header and at least one line")
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	known := map[string]bool{}
	for _, c := range csvColumns {
		known[c] = true
	}
	for h := range col {
		if !known[h] {
			return nil, fmt.Errorf("portfolio: csv: unknown column %q (accepted: %s)", h, strings.Join(csvColumns, ", "))
		}
	}
	for _, need := range []string{"date", "type"} {
		if _, ok := col[need]; !ok {
			return nil, fmt.Errorf("portfolio: csv needs a %s column", need)
		}
	}
	var rows []csvRow
	for i, rec := range records[1:] {
		if len(rec) == 1 && rec[0] == "" {
			continue
		}
		r := csvRow{line: i + 2, v: map[string]string{}}
		for name, idx := range col {
			if idx < len(rec) {
				r.v[name] = strings.TrimSpace(rec[idx])
			}
		}
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		return nil, errors.New("portfolio: csv has no data lines")
	}
	return rows, nil
}

// parseFlexibleDate accepts YYYY-MM-DD, AAAAMMDD and DD/MM/YYYY.
func parseFlexibleDate(s string) (civil.Date, error) {
	s = strings.TrimSpace(s)
	if len(s) == 10 && s[2] == '/' && s[5] == '/' {
		s = s[6:10] + "-" + s[3:5] + "-" + s[0:2]
	}
	return civil.Parse(s)
}

// parseMoney accepts "36.50", "36,50", "1.234,56", "1,234.56" and "R$ 36,50".
func parseMoney(s string) (dec.Cents, error) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "R$"))
	if strings.Contains(s, ",") && strings.Contains(s, ".") {
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			s = strings.ReplaceAll(s, ".", "") // 1.234,56
		} else {
			s = strings.ReplaceAll(s, ",", "") // 1,234.56
		}
	}
	s = strings.ReplaceAll(s, ",", ".")
	v, err := dec.ParseDecimal(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", s)
	}
	return v, nil
}
