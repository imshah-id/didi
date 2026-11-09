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

// Import formats (RF-31, RF-32).
const (
	FormatDidi = "didi" // the CSV of PRD-F11 §6.2
	FormatB3   = "b3"   // the trading extract of the B3 investor area (xlsx or csv)
)

// ImportParams describe one movements import.
type ImportParams struct {
	Portfolio  string // name; default principal
	Path       string
	Format     string // didi (default) | b3 (either extract of the investor area, told apart by the header)
	Reason     string // audit trail
	WithTrades bool   // Movimentação extract: record 'Transferência - Liquidação' lines as compra/venda on the settlement date (PRD-F11 §7.4)
}

// CSVImportResult summarises one movements import (RF-31, RF-32, RF-42).
type CSVImportResult struct {
	ImportID   int64    `json:"import_id"`
	Status     string   `json:"status"` // completed | noop
	Format     string   `json:"format"`
	Extract    string   `json:"extract,omitempty"` // b3: negociacao | movimentacao
	FileName   string   `json:"file_name"`
	SHA256     string   `json:"sha256"`
	Portfolio  string   `json:"portfolio"`
	Lines      int      `json:"lines"`
	Created    int      `json:"created"`
	Duplicates int      `json:"duplicates"` // same portfolio, date, type, ISIN, quantity, price and value already recorded
	Skipped    int      `json:"skipped"`    // lines outside the model, listed in skipped_lines with the reason
	Skipped_   []string `json:"skipped_lines,omitempty"`
	Reconciled []string `json:"reconciled,omitempty"` // Movimentação: lines matched to events, fractions or estimates already in the base
	Warnings   []string `json:"warnings,omitempty"`
	Revision   int64    `json:"revision"`
	Note       string   `json:"note,omitempty"`
}

// CSV columns of the Didi format (PRD-F11 §6.2). Header names are
// case-insensitive; either isin or codneg identifies the instrument.
var csvColumns = []string{"date", "type", "isin", "codneg", "quantity", "price", "fees", "value", "account", "note", "event_id"}

// parsedRow is one movement read from a file, with its line for messages.
type parsedRow struct {
	line    int
	n       NewMovement
	settled bool // Movimentação: a trade recorded on its settlement date (dedup against the trade-dated one)
}

// parsedFile is what a format adapter returns.
type parsedFile struct {
	rows     []parsedRow
	skipped  []string // "line N: why" for lines the model does not cover
	warnings []string
	lenient  bool       // a ticker that does not resolve skips the line instead of rejecting the file
	mov      *movParsed // Movimentação extract: the steps that need the book
}

// ImportCSV imports a file in the Didi format (kept for callers of F11.1).
func (s *Service) ImportCSV(ctx context.Context, portfolioName, path, reason string) (*CSVImportResult, error) {
	return s.Import(ctx, ImportParams{Portfolio: portfolioName, Path: path, Format: FormatDidi, Reason: reason})
}

// Import records movements from a file into a portfolio. The whole file is
// parsed and validated first, then written in one transaction and replayed:
// one bad line, or a sale above the position, rejects the file. Identical
// content is a recorded no-op. Lines equal to a movement already in the base
// (same portfolio, date, type, ISIN, quantity, price, value) are counted as
// duplicates and skipped — so overlapping extracts can be imported in
// sequence; two equal lines inside the same file are both recorded (two
// fills of the same order).
func (s *Service) Import(ctx context.Context, p ImportParams) (*CSVImportResult, error) {
	format := strings.ToLower(strings.TrimSpace(p.Format))
	if format == "" {
		format = FormatDidi
	}
	if format != FormatDidi && format != FormatB3 {
		return nil, fmt.Errorf("portfolio: unknown import format %q (accepted: %s, %s)", p.Format, FormatDidi, FormatB3)
	}
	abs, err := filepath.Abs(p.Path)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	res := &CSVImportResult{Format: format, FileName: filepath.Base(abs), SHA256: sha, Portfolio: orDefault(p.Portfolio)}

	// The adapter, the import kind and the movement source.
	var parse func() (*parsedFile, error)
	var kind, source string
	switch format {
	case FormatDidi:
		kind, source = "portfolio_csv", SourceCSV
		parse = func() (*parsedFile, error) { return parseDidiCSV(data, res.Portfolio) }
	case FormatB3:
		grid, hdr, extract, err := detectB3(data)
		if err != nil {
			return nil, err
		}
		res.Extract, source = extract, SourceB3
		if extract == ExtractNegociacao {
			kind = "portfolio_b3"
			parse = func() (*parsedFile, error) { return parseB3Extract(grid, hdr, res.Portfolio) }
		} else {
			kind = "portfolio_b3mov"
			parse = func() (*parsedFile, error) { return parseB3Movimentacao(grid, hdr, res.Portfolio, p.WithTrades) }
		}
	}

	var prev int64
	err = s.db.QueryRowContext(ctx, `SELECT id FROM imports WHERE sha256 = ? AND status = 'completed' AND kind = ? ORDER BY id DESC LIMIT 1`, sha, kind).Scan(&prev)
	if err == nil {
		res.Status = "noop"
		res.Note = fmt.Sprintf("identical file already imported as #%d", prev)
		res.Revision, _ = store.Revision(ctx, s.db)
		now := store.Now()
		out, err := s.db.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, finished_at, status, note)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'noop', ?)`, kind, res.FileName, abs, sha, len(data), now, now, res.Note)
		if err != nil {
			return nil, err
		}
		res.ImportID, _ = out.LastInsertId()
		return res, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	pf, err := parse()
	if err != nil {
		return nil, err
	}
	deferred := 0
	if pf.mov != nil {
		deferred = len(pf.mov.deferred)
	}
	res.Lines = len(pf.rows) + len(pf.skipped) + deferred
	res.Skipped_, res.Warnings = pf.skipped, pf.warnings
	if len(pf.rows) == 0 && deferred == 0 {
		return nil, fmt.Errorf("portfolio: %s: no importable line (%d skipped: %s)", res.FileName, len(pf.skipped), strings.Join(pf.skipped, "; "))
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	book, _, err := ensurePortfolio(ctx, tx, p.Portfolio)
	if err != nil {
		return nil, err
	}
	out, err := tx.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, status, records_total)
		VALUES (?, ?, ?, ?, ?, ?, 'failed', ?)`, kind, res.FileName, abs, sha, len(data), store.Now(), res.Lines)
	if err != nil {
		return nil, err
	}
	res.ImportID, _ = out.LastInsertId()

	var created []int64
	createdRows := map[int64]parsedRow{}
	for _, r := range pf.rows {
		n := r.n
		if err := resolveInstrument(ctx, tx, &n); err != nil {
			if pf.lenient {
				res.Skipped_ = append(res.Skipped_, fmt.Sprintf("line %d: %s %s on %s: %v", r.line, n.Type, n.CodNeg, n.TradeDate, err))
				continue
			}
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		dup, err := isDuplicate(ctx, tx, book.ID, res.ImportID, n)
		if err != nil {
			return nil, err
		}
		if !dup && r.settled {
			if dup, err = isSettledDuplicate(ctx, tx, book.ID, res.ImportID, n); err != nil {
				return nil, err
			}
		}
		if dup {
			res.Duplicates++
			continue
		}
		line := int64(r.line)
		id, err := insertMovement(ctx, tx, book.ID, n, source, &res.ImportID, &line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		created = append(created, id)
		createdRows[id] = r
	}
	if _, err := replay(ctx, tx, book.ID, farFuture); err != nil {
		return nil, err
	}
	if pf.mov != nil {
		more, err := s.reconcileMov(ctx, tx, book.ID, res, pf, source, createdRows)
		if err != nil {
			return nil, err
		}
		created = append(created, more...)
		if len(more) > 0 {
			if _, err := replay(ctx, tx, book.ID, farFuture); err != nil {
				return nil, err
			}
		}
	}
	res.Created = len(created)
	res.Skipped = len(res.Skipped_)
	if res.Created == 0 && res.Duplicates == 0 {
		return nil, fmt.Errorf("portfolio: %s: no importable line (%d skipped: %s)", res.FileName, res.Skipped, strings.Join(res.Skipped_, "; "))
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
		if err := logChange(ctx, tx, id, "created", nil, map[string]any{"source": source, "format": format, "extract": res.Extract, "file": res.FileName, "import_id": res.ImportID}, p.Reason, res.Revision); err != nil {
			return nil, err
		}
	}
	res.Note = fmt.Sprintf("%d lines, %d movements created, %d duplicates, %d skipped", res.Lines, res.Created, res.Duplicates, res.Skipped)
	if len(res.Reconciled) > 0 {
		res.Note += fmt.Sprintf(", %d reconciled", len(res.Reconciled))
	}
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

// --- Didi CSV (§6.2) -----------------------------------------------------------

type csvRow struct {
	line int
	v    map[string]string
}

// parseDidiCSV reads and validates the Didi format.
func parseDidiCSV(data []byte, portfolio string) (*parsedFile, error) {
	rows, err := parseMovementsCSV(data)
	if err != nil {
		return nil, err
	}
	pf := &parsedFile{}
	for _, r := range rows {
		n, err := r.toMovement(portfolio)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		pf.rows = append(pf.rows, parsedRow{line: r.line, n: n})
	}
	return pf, nil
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
	records, err := readCSV(data)
	if err != nil {
		return nil, err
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

// readCSV decodes a CSV with either separator, tolerating a BOM and ragged rows.
func readCSV(data []byte) ([][]string, error) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	sep := ','
	if first := strings.SplitN(text, "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		sep = ';'
	}
	cr := csv.NewReader(strings.NewReader(text))
	cr.Comma = sep
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	cr.LazyQuotes = true
	records, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("portfolio: csv: %w", err)
	}
	return records, nil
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
