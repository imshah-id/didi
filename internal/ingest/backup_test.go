package ingest_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
)

// PRD §8 "Restaurar uma cópia": queries return the same content and new
// imports keep working on the restored base.
func TestBackupAndRestore(t *testing.T) {
	e := newEnv(t)
	e.importOK(e.file("a.txt", cotahisttest.Cash("PETR4", d1, 4000), cotahisttest.Cash("PETR4", d2, 4100)))
	ctx := context.Background()
	// Originals of the other sources live in subdirectories (CVM documents,
	// Banco Central payloads, manual CSVs, portfolio statements): they travel
	// with the backup too.
	sub := filepath.Join(e.db.Dir, store.OriginalsDir, "cvm")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "1000-v1.pdf"), []byte("%PDF"), 0o644); err != nil {
		t.Fatal(err)
	}

	bdir := filepath.Join(t.TempDir(), "bkp")
	res, err := e.db.Backup(ctx, bdir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Originals != 2 || res.Revision != 1 || res.DBBytes == 0 {
		t.Fatalf("backup %+v", *res)
	}
	// A second backup into the same dir is refused.
	if _, err := e.db.Backup(ctx, bdir); err == nil {
		t.Error("overwrite accepted")
	}

	// "Restore" = open the backup directory as a data dir.
	rdb, err := store.Open(bdir)
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()
	orig, _ := query.New(e.db).History(ctx, query.HistoryParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}})
	rest, err := query.New(rdb).History(ctx, query.HistoryParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rest.Items) != len(orig.Items) || rest.Revision != orig.Revision || rest.Items[1].Close != 4100 {
		t.Errorf("restored differs: %d vs %d items, rev %d vs %d", len(rest.Items), len(orig.Items), rest.Revision, orig.Revision)
	}
	if entries, _ := os.ReadDir(filepath.Join(bdir, store.OriginalsDir)); len(entries) != 2 { // the COTAHIST file and cvm/
		t.Errorf("originals restored = %d", len(entries))
	}
	if b, err := os.ReadFile(filepath.Join(bdir, store.OriginalsDir, "cvm", "1000-v1.pdf")); err != nil || string(b) != "%PDF" {
		t.Errorf("original in a subdirectory not copied: %q %v", b, err)
	}

	// New imports work on the restored base and preserve originals there.
	r, err := ingest.New(rdb).ImportFile(ctx, e.file("b.txt", cotahisttest.Cash("VALE3", d1, 7000)))
	if err != nil || r.Accepted != 1 || r.Revision != 2 {
		t.Fatalf("import on restored base: %+v %v", r, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(bdir, store.OriginalsDir)); len(entries) != 3 {
		t.Errorf("originals after import = %d", len(entries))
	}
}
