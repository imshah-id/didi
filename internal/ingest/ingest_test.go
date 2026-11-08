package ingest_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

var (
	d1 = civil.Of(2024, 1, 2)
	d2 = civil.Of(2024, 1, 3)
	d3 = civil.Of(2024, 1, 4)
)

type env struct {
	t   *testing.T
	db  *store.DB
	im  *ingest.Importer
	dir string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &env{t: t, db: db, im: ingest.New(db), dir: dir}
}

func (e *env) file(name string, quotes ...cotahist.Quote) string {
	e.t.Helper()
	p := filepath.Join(e.dir, name)
	if err := os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), quotes), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) importOK(path string) *ingest.Result {
	e.t.Helper()
	r, err := e.im.ImportFile(context.Background(), path)
	if err != nil {
		e.t.Fatalf("import %s: %v", filepath.Base(path), err)
	}
	return r
}

func (e *env) count(q string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := e.db.QueryRow(q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) revision() int64 {
	rev, err := store.Revision(context.Background(), e.db)
	if err != nil {
		e.t.Fatal(err)
	}
	return rev
}

func TestFirstImport(t *testing.T) {
	e := newEnv(t)
	opt := cotahisttest.Cash("PETRA100", d1, 100)
	opt.TpMerc = "070" // option: out of scope
	p := e.file("a.txt",
		cotahisttest.Cash("PETR4", d1, 4000),
		cotahisttest.Cash("PETR4", d2, 4100),
		cotahisttest.Cash("VALE3", d1, 7000),
		opt,
	)
	r := e.importOK(p)

	if r.Status != ingest.StatusCompleted || r.RecordsTotal != 4 || r.Accepted != 3 || r.OutOfScope != 1 || r.Duplicated != 0 || r.Conflicted != 0 {
		t.Fatalf("result %+v", *r)
	}
	if r.Revision != 1 || e.revision() != 1 {
		t.Errorf("revision = %d", r.Revision)
	}
	if n := e.count(`SELECT COUNT(*) FROM observations`); n != 3 {
		t.Errorf("observations = %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM instruments`); n != 2 {
		t.Errorf("instruments = %d", n)
	}
	var first, last string
	var cnt int64
	if err := e.db.QueryRow(`SELECT first_date, last_date, obs_count FROM instruments WHERE codneg = 'PETR4'`).Scan(&first, &last, &cnt); err != nil {
		t.Fatal(err)
	}
	if first != "2024-01-02" || last != "2024-01-03" || cnt != 2 {
		t.Errorf("instrument stats %s %s %d", first, last, cnt)
	}
	// Provenance.
	var importID, line int64
	if err := e.db.QueryRow(`SELECT import_id, line_no FROM observations o JOIN instruments i ON i.id = o.instrument_id WHERE i.codneg = 'VALE3'`).Scan(&importID, &line); err != nil {
		t.Fatal(err)
	}
	if importID != r.ImportID || line != 4 {
		t.Errorf("provenance import=%d line=%d", importID, line)
	}
	// Original preserved.
	entries, _ := os.ReadDir(filepath.Join(e.dir, store.OriginalsDir))
	if len(entries) != 1 {
		t.Errorf("originals = %d", len(entries))
	}
}

func TestReimportIsNoop(t *testing.T) {
	e := newEnv(t)
	p := e.file("a.txt", cotahisttest.Cash("PETR4", d1, 4000))
	e.importOK(p)
	r := e.importOK(p)
	if r.Status != ingest.StatusNoop || r.Revision != 1 || e.revision() != 1 {
		t.Fatalf("result %+v", *r)
	}
	if n := e.count(`SELECT COUNT(*) FROM imports WHERE status = 'noop'`); n != 1 {
		t.Errorf("noop rows = %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM observations`); n != 1 {
		t.Errorf("observations = %d", n)
	}
}

func TestOverlapDeduplicates(t *testing.T) {
	e := newEnv(t)
	e.importOK(e.file("jan.txt",
		cotahisttest.Cash("PETR4", d1, 4000),
		cotahisttest.Cash("PETR4", d2, 4100),
	))
	// Different file (different trailer count) sharing d2 and adding d3.
	r := e.importOK(e.file("daily.txt",
		cotahisttest.Cash("PETR4", d2, 4100),
		cotahisttest.Cash("PETR4", d3, 4200),
		cotahisttest.Cash("VALE3", d3, 7000),
	))
	if r.Accepted != 2 || r.Duplicated != 1 || r.Conflicted != 0 {
		t.Fatalf("result %+v", *r)
	}
	if n := e.count(`SELECT COUNT(*) FROM observations`); n != 4 {
		t.Errorf("observations = %d", n)
	}
	if e.revision() != 2 {
		t.Errorf("revision = %d", e.revision())
	}
}

func TestConflictIsFlaggedNotOverwritten(t *testing.T) {
	e := newEnv(t)
	e.importOK(e.file("a.txt", cotahisttest.Cash("PETR4", d1, 4000)))
	r := e.importOK(e.file("b.txt", cotahisttest.Cash("PETR4", d1, 4001)))
	if r.Accepted != 0 || r.Conflicted != 1 || r.Duplicated != 0 {
		t.Fatalf("result %+v", *r)
	}
	if e.revision() != 1 {
		t.Errorf("revision changed to %d on a conflict-only import", e.revision())
	}
	if n := e.count(`SELECT preult FROM observations`); n != 4000 {
		t.Errorf("stored close = %d, want original 4000", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM conflicts WHERE resolved_at IS NULL`); n != 1 {
		t.Errorf("open conflicts = %d", n)
	}
}

func TestResolveAcceptIncoming(t *testing.T) {
	e := newEnv(t)
	e.importOK(e.file("a.txt", cotahisttest.Cash("PETR4", d1, 4000)))
	rb := e.importOK(e.file("b.txt", cotahisttest.Cash("PETR4", d1, 4001)))

	ctx := context.Background()
	if _, err := e.im.Resolve(ctx, ingest.ResolveParams{ImportID: rb.ImportID, Decision: ingest.AcceptIncoming}); err == nil {
		t.Fatal("expected error without reason")
	}
	rr, err := e.im.Resolve(ctx, ingest.ResolveParams{ImportID: rb.ImportID, Decision: ingest.AcceptIncoming, Reason: "B3 republished"})
	if err != nil {
		t.Fatal(err)
	}
	if rr.Resolved != 1 || rr.Replaced != 1 || rr.Revision != 2 {
		t.Fatalf("resolve %+v", *rr)
	}
	var close, importID int64
	if err := e.db.QueryRow(`SELECT preult, import_id FROM observations`).Scan(&close, &importID); err != nil {
		t.Fatal(err)
	}
	if close != 4001 || importID != rb.ImportID {
		t.Errorf("close=%d import=%d", close, importID)
	}
	if n := e.count(`SELECT COUNT(*) FROM conflicts WHERE resolved_at IS NULL`); n != 0 {
		t.Errorf("open conflicts = %d", n)
	}
	// Re-importing b is now a duplicate-free noop by hash; a third file with
	// the accepted value is a plain duplicate.
	r := e.importOK(e.file("c.txt", cotahisttest.Cash("PETR4", d1, 4001), cotahisttest.Cash("VALE3", d1, 7000)))
	if r.Duplicated != 1 || r.Conflicted != 0 || r.Accepted != 1 {
		t.Errorf("after resolve: %+v", *r)
	}
}

func TestResolveKeepExisting(t *testing.T) {
	e := newEnv(t)
	e.importOK(e.file("a.txt", cotahisttest.Cash("PETR4", d1, 4000)))
	rb := e.importOK(e.file("b.txt", cotahisttest.Cash("PETR4", d1, 4001)))
	rr, err := e.im.Resolve(context.Background(), ingest.ResolveParams{ImportID: rb.ImportID, Decision: ingest.KeepExisting, Reason: "typo in source"})
	if err != nil {
		t.Fatal(err)
	}
	if rr.Resolved != 1 || rr.Replaced != 0 || rr.Revision != 1 {
		t.Fatalf("resolve %+v", *rr)
	}
	if n := e.count(`SELECT preult FROM observations`); n != 4000 {
		t.Errorf("close = %d", n)
	}
}

func TestFailedImportLeavesNothing(t *testing.T) {
	e := newEnv(t)
	good := cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), []cotahist.Quote{
		cotahisttest.Cash("PETR4", d1, 4000),
		cotahisttest.Cash("PETR4", d2, 4100),
	})
	// Corrupt the last quote's price field so parsing fails mid-file.
	bad := append([]byte(nil), good...)
	bad[247+60] = 'X'
	p := filepath.Join(e.dir, "bad.txt")
	os.WriteFile(p, bad, 0o644)

	r, err := e.im.ImportFile(context.Background(), p)
	if err == nil {
		t.Fatal("expected error")
	}
	if r == nil || r.Status != ingest.StatusFailed || r.Note == "" {
		t.Fatalf("result %+v", r)
	}
	if n := e.count(`SELECT COUNT(*) FROM observations`); n != 0 {
		t.Errorf("observations = %d after failed import", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM imports WHERE status = 'failed'`); n != 1 {
		t.Errorf("failed rows = %d", n)
	}
	if e.revision() != 0 {
		t.Errorf("revision = %d", e.revision())
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, store.OriginalsDir)); len(entries) != 0 {
		t.Errorf("original preserved for failed import")
	}
	// The same file can be fixed and retried.
	e.importOK(e.file("fixed.txt", cotahisttest.Cash("PETR4", d1, 4000), cotahisttest.Cash("PETR4", d2, 4100)))
}

func TestIntraFileDuplicateRejected(t *testing.T) {
	e := newEnv(t)
	p := e.file("dup.txt", cotahisttest.Cash("PETR4", d1, 4000), cotahisttest.Cash("PETR4", d1, 4000))
	if _, err := e.im.ImportFile(context.Background(), p); err == nil {
		t.Fatal("expected rejection")
	}
	if n := e.count(`SELECT COUNT(*) FROM observations`); n != 0 {
		t.Errorf("observations = %d", n)
	}
}

func TestDistinctBDIAreDistinctInstruments(t *testing.T) {
	e := newEnv(t)
	frac := cotahisttest.Cash("PETR4", d1, 4000)
	frac.CodBDI = "96"
	frac.PreUlt = 4005
	e.importOK(e.file("a.txt", cotahisttest.Cash("PETR4", d1, 4000), frac))
	if n := e.count(`SELECT COUNT(*) FROM instruments WHERE codneg = 'PETR4'`); n != 2 {
		t.Errorf("instruments = %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM conflicts`); n != 0 {
		t.Errorf("conflicts = %d (different BDI must not collide)", n)
	}
}

func TestZipImport(t *testing.T) {
	e := newEnv(t)
	txt := e.file("COTAHIST_A2024.TXT", cotahisttest.Cash("PETR4", d1, 4000))
	zipPath := filepath.Join(e.dir, "COTAHIST_A2024.ZIP")
	zipFiles(t, zipPath, map[string]string{"COTAHIST_A2024.TXT": txt})
	r := e.importOK(zipPath)
	if r.Accepted != 1 {
		t.Fatalf("result %+v", *r)
	}
	_ = dec.Cents(0)
}
