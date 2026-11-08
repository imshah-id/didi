package updater_test

import (
	"archive/zip"
	"os"
)

// writeZip writes a single-entry ZIP at dst.
func writeZip(dst, entry string, data []byte) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	w, err := zw.Create(entry)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	return zw.Close()
}
