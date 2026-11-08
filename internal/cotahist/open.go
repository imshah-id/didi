package cotahist

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Source is an opened COTAHIST text stream plus where it came from.
type Source struct {
	io.ReadCloser
	// EntryName is the TXT file name inside the archive, or the file's own
	// base name for a plain TXT.
	EntryName string
}

// Open opens a COTAHIST file given as plain TXT or as a ZIP containing exactly
// one TXT entry. The ZIP is read in streaming fashion; nothing is extracted
// to disk.
func Open(path string) (*Source, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(filepath.Ext(path), ".zip") {
		return &Source{ReadCloser: f, EntryName: filepath.Base(path)}, nil
	}

	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("cotahist: %s: %w", path, err)
	}
	var entry *zip.File
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		if entry != nil {
			f.Close()
			return nil, fmt.Errorf("cotahist: %s: archive has more than one file (%s, %s); import them separately", path, entry.Name, zf.Name)
		}
		entry = zf
	}
	if entry == nil {
		f.Close()
		return nil, fmt.Errorf("cotahist: %s: archive is empty", path)
	}
	rc, err := entry.Open()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("cotahist: %s: %s: %w", path, entry.Name, err)
	}
	return &Source{
		ReadCloser: &zipEntry{ReadCloser: rc, file: f},
		EntryName:  filepath.Base(entry.Name),
	}, nil
}

// zipEntry closes both the entry stream and the underlying archive file.
type zipEntry struct {
	io.ReadCloser
	file *os.File
}

func (z *zipEntry) Close() error {
	err := z.ReadCloser.Close()
	if cerr := z.file.Close(); err == nil {
		err = cerr
	}
	return err
}
