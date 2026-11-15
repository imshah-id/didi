package store

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// BackupResult describes what a backup produced.
type BackupResult struct {
	Dir       string `json:"dir"`
	DBBytes   int64  `json:"db_bytes"`
	Originals int    `json:"originals"`
	Revision  int64  `json:"revision"`
}

// Backup writes a consistent copy of the database and the preserved source
// files into dir, which must not already contain a database.
//
// The database is copied with VACUUM INTO, which produces a single, compact,
// transactionally consistent file even while the WAL is in use; so a backup
// never requires stopping readers. Restoring is copying the directory back
// (see docs/pt/backup.md).
func (d *DB) Backup(ctx context.Context, dir string) (*BackupResult, error) {
	if d.Dir == ":memory:" {
		return nil, fmt.Errorf("store: cannot back up an in-memory database")
	}
	if err := os.MkdirAll(filepath.Join(dir, OriginalsDir), 0o755); err != nil {
		return nil, err
	}
	dst := filepath.Join(dir, DBFileName)
	if _, err := os.Stat(dst); err == nil {
		return nil, fmt.Errorf("store: %s already exists; choose an empty directory", dst)
	}
	if _, err := d.ExecContext(ctx, `VACUUM INTO ?`, dst); err != nil {
		return nil, fmt.Errorf("store: vacuum into: %w", err)
	}
	st, err := os.Stat(dst)
	if err != nil {
		return nil, err
	}
	res := &BackupResult{Dir: dir, DBBytes: st.Size()}
	if res.Revision, err = Revision(ctx, d); err != nil {
		return nil, err
	}

	// Every original, at any depth: the COTAHIST files sit at the top, and
	// the CVM documents, Banco Central payloads, manual CSVs and portfolio
	// statements each have a subdirectory.
	root := filepath.Join(d.Dir, OriginalsDir)
	err = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, OriginalsDir, rel)
		if e.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !e.Type().IsRegular() || strings.HasSuffix(e.Name(), ".tmp") {
			return nil // links, and files another process is still writing
		}
		if err := copyFile(path, target); err != nil {
			return err
		}
		res.Originals++
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func copyFile(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil // already there (originals are content-addressed)
	}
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
