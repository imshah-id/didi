// Package ingest loads COTAHIST files into the store.
//
// Guarantees (PRD RF-01..RF-03):
//   - a load is all-or-nothing: data from a failed or interrupted import is
//     never visible;
//   - re-importing a file with the same content is a recorded no-op;
//   - an observation already present with identical values is counted as a
//     duplicate; with different values it is recorded as a conflict and the
//     existing row is kept;
//   - every accepted observation points back to its import and line number;
//   - the source file is preserved under <data>/originals.
package ingest

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// Status of an import attempt.
const (
	StatusCompleted = "completed"
	StatusFailed    = "failed"
	StatusNoop      = "noop"
)

// Result summarises one import attempt.
type Result struct {
	ImportID     int64         `json:"import_id"`
	Status       string        `json:"status"`
	FileName     string        `json:"file_name"`
	SHA256       string        `json:"sha256"`
	ArchiveName  string        `json:"archive_name,omitempty"`
	GeneratedOn  civil.Date    `json:"generated_on,omitempty"`
	Revision     int64         `json:"revision"`
	RecordsTotal int64         `json:"records_total"`
	Accepted     int64         `json:"accepted"`
	Duplicated   int64         `json:"duplicated"`
	Conflicted   int64         `json:"conflicted"`
	OutOfScope   int64         `json:"out_of_scope"`
	Rejected     int64         `json:"rejected"`
	Note         string        `json:"note,omitempty"`
	Elapsed      time.Duration `json:"elapsed_ns"`
}

// Importer loads files into a store.
type Importer struct {
	db *store.DB
	// InScope decides which quotes are persisted. Default: cash market only.
	InScope func(*cotahist.Quote) bool
	// KeepOriginal copies the source file into the data directory.
	KeepOriginal bool
	// Batch is how many staged rows go per INSERT.
	Batch int
}

// New returns an Importer with MVP defaults.
func New(db *store.DB) *Importer {
	return &Importer{
		db:           db,
		InScope:      func(q *cotahist.Quote) bool { return q.TpMerc == cotahist.MarketCash },
		KeepOriginal: db.Dir != ":memory:",
		Batch:        400,
	}
}

// ImportFile imports one TXT or ZIP file. The returned Result is non-nil
// whenever the attempt was recorded, even on failure; err is non-nil when the
// import did not complete.
func (im *Importer) ImportFile(ctx context.Context, path string) (*Result, error) {
	start := time.Now()
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	res := &Result{FileName: filepath.Base(abs), Status: StatusFailed}

	sum, size, err := hashFile(abs)
	if err != nil {
		return nil, err
	}
	res.SHA256 = sum

	// Same content already loaded? Record and stop (RF-02).
	var prev int64
	err = im.db.QueryRowContext(ctx,
		`SELECT id FROM imports WHERE sha256 = ? AND status = 'completed' ORDER BY id DESC LIMIT 1`, sum).Scan(&prev)
	switch {
	case err == nil:
		res.Status = StatusNoop
		res.Note = fmt.Sprintf("identical content already imported as #%d", prev)
		res.Revision, _ = store.Revision(ctx, im.db)
		res.ImportID, err = im.record(ctx, abs, size, res)
		res.Elapsed = time.Since(start)
		return res, err
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}

	err = im.load(ctx, abs, size, res)
	res.Elapsed = time.Since(start)
	if err != nil {
		res.Status = StatusFailed
		res.Note = err.Error()
		if id, rerr := im.record(ctx, abs, size, res); rerr == nil {
			res.ImportID = id
		}
		return res, err
	}
	return res, nil
}

// record inserts a standalone imports row (noop or failed) outside the load
// transaction.
func (im *Importer) record(ctx context.Context, abs string, size int64, r *Result) (int64, error) {
	now := store.Now()
	out, err := im.db.ExecContext(ctx, `
		INSERT INTO imports(file_name, source_path, sha256, size_bytes, archive_name, generated_on,
		                    started_at, finished_at, status, revision, records_total, out_of_scope, note)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.FileName, abs, r.SHA256, size, nullIfEmpty(r.ArchiveName), nullIfZero(r.GeneratedOn),
		now, now, r.Status, r.Revision, r.RecordsTotal, r.OutOfScope, r.Note)
	if err != nil {
		return 0, err
	}
	return out.LastInsertId()
}

// load runs the whole import inside one transaction.
func (im *Importer) load(ctx context.Context, abs string, size int64, res *Result) (err error) {
	src, err := cotahist.Open(abs)
	if err != nil {
		return err
	}
	defer src.Close()

	rd := cotahist.NewReader(src)
	hdr, err := rd.Header()
	if err != nil {
		return err
	}
	res.ArchiveName = hdr.ArchiveName
	res.GeneratedOn = hdr.GeneratedOn

	tx, err := im.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()

	out, err := tx.ExecContext(ctx, `
		INSERT INTO imports(file_name, source_path, sha256, size_bytes, archive_name, generated_on, started_at, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'failed')`,
		res.FileName, abs, res.SHA256, size, hdr.ArchiveName, hdr.GeneratedOn.String(), store.Now())
	if err != nil {
		return err
	}
	importID, err := out.LastInsertId()
	if err != nil {
		return err
	}
	res.ImportID = importID

	if _, err = tx.ExecContext(ctx, createStaging); err != nil {
		return fmt.Errorf("ingest: staging: %w", err)
	}

	// Stream quotes into staging.
	st := &stager{tx: tx, ctx: ctx, batch: im.Batch}
	for {
		q, rerr := rd.Next()
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return rerr
		}
		res.RecordsTotal++
		if !im.InScope(q) {
			res.OutOfScope++
			continue
		}
		if err = st.add(q); err != nil {
			return err
		}
	}
	if err = st.flush(); err != nil {
		return err
	}

	// A file whose own records collide on identity is rejected whole: we
	// cannot know which one the source meant.
	if err = checkIntraFileDuplicates(ctx, tx); err != nil {
		return err
	}

	if err = im.classify(ctx, tx, importID, res); err != nil {
		return err
	}

	if got := res.Accepted + res.Duplicated + res.Conflicted + res.OutOfScope; got != res.RecordsTotal {
		return fmt.Errorf("ingest: accounting mismatch: %d classified of %d records", got, res.RecordsTotal)
	}

	res.Revision, err = store.Revision(ctx, tx)
	if err != nil {
		return err
	}
	if res.Accepted > 0 {
		if res.Revision, err = store.BumpRevision(ctx, tx); err != nil {
			return err
		}
	}

	var stored any
	if im.KeepOriginal {
		p, cerr := im.preserve(abs, res.SHA256)
		if cerr != nil {
			return cerr
		}
		stored = p
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE imports SET finished_at = ?, status = 'completed', revision = ?, stored_path = ?,
		       records_total = ?, accepted = ?, duplicated = ?, conflicted = ?, out_of_scope = ?, rejected = 0
		WHERE id = ?`,
		store.Now(), res.Revision, stored,
		res.RecordsTotal, res.Accepted, res.Duplicated, res.Conflicted, res.OutOfScope, importID)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	res.Status = StatusCompleted
	return nil
}

// The temp table is connection-scoped and survives a commit, so a previous
// import on the same pooled connection may have left it behind.
const createStaging = `
DROP TABLE IF EXISTS temp.staging;
CREATE TEMP TABLE staging (
    line_no       INTEGER NOT NULL,
    trade_date    TEXT    NOT NULL,
    codneg        TEXT    NOT NULL,
    tpmerc        TEXT    NOT NULL,
    codbdi        TEXT    NOT NULL,
    prazot        TEXT    NOT NULL,
    nomres TEXT NOT NULL, especi TEXT NOT NULL, modref TEXT NOT NULL, fatcot INTEGER NOT NULL,
    codisi TEXT NOT NULL, dismes TEXT NOT NULL,
    preabe INTEGER NOT NULL, premax INTEGER NOT NULL, premin INTEGER NOT NULL, premed INTEGER NOT NULL,
    preult INTEGER NOT NULL, preofc INTEGER NOT NULL, preofv INTEGER NOT NULL,
    totneg INTEGER NOT NULL, quatot INTEGER NOT NULL, voltot INTEGER NOT NULL,
    instrument_id INTEGER
)`

// stager batches staging inserts.
type stager struct {
	tx    *sql.Tx
	ctx   context.Context
	batch int
	args  []any
	rows  int
}

const stagingCols = 6 + 16 // identity+line cols + value cols

func (s *stager) add(q *cotahist.Quote) error {
	s.args = append(s.args, q.Line, q.TradeDate.String(), q.CodNeg, q.TpMerc, q.CodBDI, q.PrazoT)
	s.args = append(s.args, valuesOf(q).args()...)
	s.rows++
	if s.rows >= s.batch {
		return s.flush()
	}
	return nil
}

func (s *stager) flush() error {
	if s.rows == 0 {
		return nil
	}
	row := "(" + strings.TrimSuffix(strings.Repeat("?,", stagingCols), ",") + ")"
	q := "INSERT INTO staging(line_no, trade_date, codneg, tpmerc, codbdi, prazot, " +
		strings.Join(valueColumns, ", ") + ") VALUES " +
		strings.TrimSuffix(strings.Repeat(row+",", s.rows), ",")
	if _, err := s.tx.ExecContext(s.ctx, q, s.args...); err != nil {
		return fmt.Errorf("ingest: stage rows: %w", err)
	}
	s.args = s.args[:0]
	s.rows = 0
	return nil
}

func checkIntraFileDuplicates(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT codneg, codbdi, trade_date, COUNT(*)
		FROM staging GROUP BY codneg, tpmerc, codbdi, prazot, trade_date
		HAVING COUNT(*) > 1 LIMIT 5`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var dups []string
	for rows.Next() {
		var codneg, codbdi, date string
		var n int
		if err := rows.Scan(&codneg, &codbdi, &date, &n); err != nil {
			return err
		}
		dups = append(dups, fmt.Sprintf("%s/%s@%s x%d", codneg, codbdi, date, n))
	}
	if len(dups) > 0 {
		return fmt.Errorf("ingest: file repeats the same identity: %s", strings.Join(dups, ", "))
	}
	return rows.Err()
}

// classify resolves instruments and splits staged rows into duplicates,
// conflicts and new observations.
func (im *Importer) classify(ctx context.Context, tx *sql.Tx, importID int64, res *Result) error {
	exec := func(q string, args ...any) (int64, error) {
		out, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return 0, err
		}
		return out.RowsAffected()
	}

	if _, err := exec(`
		INSERT OR IGNORE INTO instruments(codneg, tpmerc, codbdi, prazot)
		SELECT DISTINCT codneg, tpmerc, codbdi, prazot FROM staging`); err != nil {
		return fmt.Errorf("ingest: instruments: %w", err)
	}
	if _, err := exec(`
		UPDATE staging SET instrument_id = (
			SELECT id FROM instruments i
			WHERE i.codneg = staging.codneg AND i.tpmerc = staging.tpmerc
			  AND i.codbdi = staging.codbdi AND i.prazot = staging.prazot)`); err != nil {
		return fmt.Errorf("ingest: resolve instruments: %w", err)
	}
	if _, err := exec(`CREATE INDEX staging_key ON staging(instrument_id, trade_date)`); err != nil {
		return err
	}

	same := make([]string, len(valueColumns))
	for i, c := range valueColumns {
		same[i] = "o." + c + " = s." + c
	}
	equal := strings.Join(same, " AND ")

	// Duplicates: identical values already present.
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM staging s
		JOIN observations o ON o.instrument_id = s.instrument_id AND o.trade_date = s.trade_date
		WHERE `+equal).Scan(&res.Duplicated); err != nil {
		return fmt.Errorf("ingest: duplicates: %w", err)
	}

	// Conflicts: same identity, different values. Keep existing, log both.
	n, err := exec(`
		WITH cand AS (
			SELECT s.instrument_id, s.trade_date, o.import_id AS ex_import, o.line_no AS ex_line, s.line_no,
			       `+jsonObject("o")+` AS existing_json,
			       `+jsonObject("s")+` AS incoming_json
			FROM staging s
			JOIN observations o ON o.instrument_id = s.instrument_id AND o.trade_date = s.trade_date
			WHERE NOT (`+equal+`)
		)
		INSERT INTO conflicts(instrument_id, trade_date, existing_import_id, existing_line_no,
		                      import_id, line_no, existing_json, incoming_json, detected_at)
		SELECT instrument_id, trade_date, ex_import, ex_line, ?, line_no, existing_json, incoming_json, ?
		FROM cand`, importID, store.Now())
	if err != nil {
		return fmt.Errorf("ingest: conflicts: %w", err)
	}
	res.Conflicted = n

	// New observations.
	cols := strings.Join(valueColumns, ", ")
	scols := "s." + strings.Join(valueColumns, ", s.")
	n, err = exec(`
		INSERT INTO observations(instrument_id, trade_date, `+cols+`, import_id, line_no)
		SELECT s.instrument_id, s.trade_date, `+scols+`, ?, s.line_no
		FROM staging s
		WHERE NOT EXISTS (
			SELECT 1 FROM observations o
			WHERE o.instrument_id = s.instrument_id AND o.trade_date = s.trade_date)`, importID)
	if err != nil {
		return fmt.Errorf("ingest: insert observations: %w", err)
	}
	res.Accepted = n

	if res.Accepted > 0 {
		if err := refreshInstruments(ctx, tx, `SELECT DISTINCT instrument_id FROM staging`); err != nil {
			return err
		}
	}
	return nil
}

// refreshInstruments recomputes the denormalised instrument columns for the
// ids selected by idQuery.
func refreshInstruments(ctx context.Context, q store.Querier, idQuery string) error {
	_, err := q.ExecContext(ctx, `
		UPDATE instruments SET
			first_date = (SELECT MIN(trade_date) FROM observations o WHERE o.instrument_id = instruments.id),
			last_date  = (SELECT MAX(trade_date) FROM observations o WHERE o.instrument_id = instruments.id),
			obs_count  = (SELECT COUNT(*)        FROM observations o WHERE o.instrument_id = instruments.id),
			nomres = COALESCE((SELECT nomres FROM observations o WHERE o.instrument_id = instruments.id ORDER BY trade_date DESC LIMIT 1), ''),
			especi = COALESCE((SELECT especi FROM observations o WHERE o.instrument_id = instruments.id ORDER BY trade_date DESC LIMIT 1), ''),
			codisi = COALESCE((SELECT codisi FROM observations o WHERE o.instrument_id = instruments.id ORDER BY trade_date DESC LIMIT 1), '')
		WHERE id IN (`+idQuery+`)`)
	if err != nil {
		return fmt.Errorf("ingest: refresh instruments: %w", err)
	}
	return nil
}

// jsonObject builds a json_object(...) over the value columns of alias.
func jsonObject(alias string) string {
	parts := make([]string, len(valueColumns))
	for i, c := range valueColumns {
		parts[i] = "'" + c + "', " + alias + "." + c
	}
	return "json_object(" + strings.Join(parts, ", ") + ")"
}

// preserve copies the source file into the originals directory.
func (im *Importer) preserve(abs, sum string) (string, error) {
	dst := im.db.OriginalsPath(sum[:16] + "_" + filepath.Base(abs))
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
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

// Seen reports whether a file with identical content was already imported
// successfully, and by which import.
func (im *Importer) Seen(ctx context.Context, path string) (importID int64, seen bool, err error) {
	sum, _, err := hashFile(path)
	if err != nil {
		return 0, false, err
	}
	err = im.db.QueryRowContext(ctx,
		`SELECT id FROM imports WHERE sha256 = ? AND status = 'completed' ORDER BY id DESC LIMIT 1`, sum).Scan(&importID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return importID, err == nil, err
}

// SeenName reports whether a file with this base name was already imported
// successfully. Cheaper than Seen (no hashing) and good enough to avoid
// re-downloading a daily file.
func (im *Importer) SeenName(ctx context.Context, name string) (bool, error) {
	var n int
	err := im.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM imports WHERE file_name = ? AND status = 'completed'`, name).Scan(&n)
	return n > 0, err
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullIfZero(d civil.Date) any {
	if d.IsZero() {
		return nil
	}
	return d.String()
}
