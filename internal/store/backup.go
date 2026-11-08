package store

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
// (see docs/BACKUP.md).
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

	entries, err := os.ReadDir(filepath.Join(d.Dir, OriginalsDir))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if err := copyFile(filepath.Join(d.Dir, OriginalsDir, e.Name()), filepath.Join(dir, OriginalsDir, e.Name())); err != nil {
			return nil, err
		}
		res.Originals++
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
