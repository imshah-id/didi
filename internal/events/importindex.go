package events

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

	"github.com/phbpx/didi/internal/cvmindex"
	"github.com/phbpx/didi/internal/store"
)

// OriginalsSubdir is where CVM files are preserved under <data>/originals.
const OriginalsSubdir = "cvm"

// IndexResult summarises one IPE index import.
type IndexResult struct {
	ImportID   int64  `json:"import_id"`
	Status     string `json:"status"` // completed | noop
	FileName   string `json:"file_name"`
	SHA256     string `json:"sha256"`
	Rows       int    `json:"rows"`
	Proventos  int    `json:"proventos_rows"`
	NewDocs    int    `json:"new_documents"`
	Unchanged  int    `json:"unchanged_documents"`
	Superseded int    `json:"superseded_documents"` // older versions retired without ever being imported
	Note       string `json:"note,omitempty"`
}

// ImportIndex registers the Relatório Proventos documents listed in an IPE
// index ZIP (RF-11). Identical content is a recorded no-op. New documents
// enter as "listed"; ProcessDocuments fetches and imports them later.
func (s *Service) ImportIndex(ctx context.Context, zipPath string) (*IndexResult, error) {
	abs, err := filepath.Abs(zipPath)
	if err != nil {
		return nil, err
	}
	sum, size, err := hashFile(abs)
	if err != nil {
		return nil, err
	}
	res := &IndexResult{FileName: filepath.Base(abs), SHA256: sum}

	var prev int64
	err = s.db.QueryRowContext(ctx, `SELECT id FROM imports WHERE sha256 = ? AND status = 'completed' AND kind = 'cvm_ipe' ORDER BY id DESC LIMIT 1`, sum).Scan(&prev)
	if err == nil {
		res.Status = "noop"
		res.Note = fmt.Sprintf("identical index already imported as #%d", prev)
		now := store.Now()
		out, err := s.db.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, finished_at, status, note)
			VALUES ('cvm_ipe', ?, ?, ?, ?, ?, ?, 'noop', ?)`, res.FileName, abs, sum, size, now, now, res.Note)
		if err != nil {
			return nil, err
		}
		res.ImportID, _ = out.LastInsertId()
		return res, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	rows, err := cvmindex.Read(abs)
	if err != nil {
		return nil, err
	}
	res.Rows = len(rows)
	prov := cvmindex.Proventos(rows)
	res.Proventos = len(prov)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	out, err := tx.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, status, records_total)
		VALUES ('cvm_ipe', ?, ?, ?, ?, ?, 'failed', ?)`, res.FileName, abs, sum, size, store.Now(), len(rows))
	if err != nil {
		return nil, err
	}
	res.ImportID, _ = out.LastInsertId()

	for _, r := range prov {
		var existing int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM event_documents WHERE source = 'cvm_ipe' AND protocol = ? AND version = ?`, r.Protocol, r.Version).Scan(&existing)
		switch {
		case err == nil:
			res.Unchanged++
			continue
		case !errors.Is(err, sql.ErrNoRows):
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO event_documents(source, protocol, version, sequence, cnpj, company, cvm_code, category,
				reference_date, delivery_date, presentation, link, status, index_import_id)
			VALUES ('cvm_ipe', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'listed', ?)`,
			r.Protocol, r.Version, strOrNil(r.Sequence), r.CNPJ, r.Company, strOrNil(r.CVMCode), r.Category,
			dateOrNil(r.ReferenceDate), dateOrNil(r.DeliveryDate), strOrNil(r.Presentation), r.Link, res.ImportID); err != nil {
			return nil, fmt.Errorf("events: document %s v%d: %w", r.Protocol, r.Version, err)
		}
		res.NewDocs++
		// Older versions never imported can be retired right away; imported
		// ones are superseded when the new version is imported (RF-13).
		n, err := tx.ExecContext(ctx, `UPDATE event_documents SET status = 'superseded', note = COALESCE(note || '; ', '') || 'superseded by version ' || ?
			WHERE source = 'cvm_ipe' AND protocol = ? AND version < ? AND status IN ('listed', 'pending', 'unavailable')`, r.Version, r.Protocol, r.Version)
		if err != nil {
			return nil, err
		}
		if k, _ := n.RowsAffected(); k > 0 {
			res.Superseded += int(k)
		}
	}

	stored, err := s.preserve(abs, sum)
	if err != nil {
		return nil, err
	}
	rev, err := store.Revision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE imports SET finished_at = ?, status = 'completed', stored_path = ?, revision = ?, accepted = ?, duplicated = ?, note = ? WHERE id = ?`,
		store.Now(), stored, rev, res.NewDocs, res.Unchanged, fmt.Sprintf("%d rows, %d proventos documents", len(rows), len(prov)), res.ImportID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	res.Status = "completed"
	return res, nil
}

// originalPath is where a CVM file is preserved.
func (s *Service) originalPath(name string) string {
	return s.db.OriginalsPath(filepath.Join(OriginalsSubdir, name))
}

// preserve copies a file into originals/cvm, named by content hash prefix.
func (s *Service) preserve(abs, sum string) (string, error) {
	dst := s.originalPath(sum[:16] + "_" + filepath.Base(abs))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	return dst, copyFile(abs, dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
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
