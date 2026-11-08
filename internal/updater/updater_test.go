package updater_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/updater"
)

// fakeFetcher serves daily files for the dates it knows; others are "not
// published" (found=false), like a holiday on B3's server.
type fakeFetcher struct {
	have    map[civil.Date][]byte
	fetched []civil.Date
}

func (f *fakeFetcher) Fetch(_ context.Context, d civil.Date, dir string) (string, bool, error) {
	f.fetched = append(f.fetched, d)
	data, ok := f.have[d]
	if !ok {
		return "", false, nil
	}
	p := filepath.Join(dir, "COTAHIST_D"+d.Time().Format("02012006")+".ZIP")
	// Plain TXT content with a .ZIP name is not valid; write TXT name instead
	// is also wrong for SeenName. Use a real zip.
	if err := writeZip(p, "COTAHIST_D"+d.Time().Format("02012006")+".TXT", data); err != nil {
		return "", false, err
	}
	return p, true, nil
}

func daily(d civil.Date, tickers ...string) []byte {
	var qs []cotahist.Quote
	for _, t := range tickers {
		qs = append(qs, cotahisttest.Cash(t, d, 1000))
	}
	return cotahisttest.Build("COTAHIST.2026", d, qs)
}

func TestRunDownloadsOnlyMissingWeekdays(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	// Base ends on Friday 2026-11-06.
	fri := civil.Of(2026, 11, 6)
	seed := filepath.Join(dir, "seed.txt")
	os.WriteFile(seed, daily(fri, "PETR4", "VALE3"), 0o644)
	if _, err := ingest.New(db).ImportFile(ctx, seed); err != nil {
		t.Fatal(err)
	}

	mon, tue, wed := civil.Of(2026, 11, 9), civil.Of(2026, 11, 10), civil.Of(2026, 11, 11)
	ff := &fakeFetcher{have: map[civil.Date][]byte{
		mon: daily(mon, "PETR4", "VALE3"),
		// tue: holiday, no file
		wed: daily(wed, "PETR4"),
	}}
	rep, err := updater.Run(ctx, db, updater.Options{Download: true, Fetcher: ff, Today: wed})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Window) != 3 || len(ff.fetched) != 3 {
		t.Errorf("window=%v fetched=%v", rep.Window, ff.fetched)
	}
	if len(rep.Downloaded) != 2 || len(rep.NotAvailable) != 1 || rep.NotAvailable[0] != "COTAHIST_D10112026.ZIP" {
		t.Errorf("downloaded=%v notavail=%v", rep.Downloaded, rep.NotAvailable)
	}
	if len(rep.Imports) != 2 || rep.Accepted != 3 || rep.Failed != 0 || rep.RevisionAfter != 3 {
		t.Errorf("report %+v", *rep)
	}

	// Second run, same day: nothing fetched again (names already imported),
	// nothing re-imported, revision unchanged.
	ff.fetched = nil
	rep, err = updater.Run(ctx, db, updater.Options{Download: true, Fetcher: ff, Today: wed})
	if err != nil {
		t.Fatal(err)
	}
	// Tuesday is retried (it might have been published late); Mon/Wed are not.
	if len(ff.fetched) != 1 || ff.fetched[0] != tue {
		t.Errorf("refetched %v", ff.fetched)
	}
	if len(rep.Imports) != 0 || len(rep.Skipped) != 2 || rep.RevisionAfter != 3 {
		t.Errorf("second run %+v", *rep)
	}
}

func TestRunRefusesHugeGap(t *testing.T) {
	dir := t.TempDir()
	db, _ := store.Open(dir)
	defer db.Close()
	ctx := context.Background()
	seed := filepath.Join(dir, "seed.txt")
	os.WriteFile(seed, daily(civil.Of(2026, 1, 2), "PETR4"), 0o644)
	ingest.New(db).ImportFile(ctx, seed)

	_, err := updater.Run(ctx, db, updater.Options{Download: true, Fetcher: &fakeFetcher{}, Today: civil.Of(2026, 11, 6), MaxDays: 30})
	if !errors.Is(err, updater.ErrGapTooLarge) {
		t.Fatalf("want ErrGapTooLarge, got %v", err)
	}
}

func TestRunEmptyBaseNeedsFrom(t *testing.T) {
	db, _ := store.Open(t.TempDir())
	defer db.Close()
	_, err := updater.Run(context.Background(), db, updater.Options{Download: true, Fetcher: &fakeFetcher{}, Today: civil.Of(2026, 11, 6)})
	if err == nil {
		t.Fatal("expected error on empty base")
	}
	ff := &fakeFetcher{have: map[civil.Date][]byte{civil.Of(2026, 11, 6): daily(civil.Of(2026, 11, 6), "PETR4")}}
	rep, err := updater.Run(context.Background(), db, updater.Options{Download: true, Fetcher: ff, Today: civil.Of(2026, 11, 6), From: civil.Of(2026, 11, 5)})
	if err != nil || rep.Accepted != 1 {
		t.Fatalf("with --from: %+v %v", rep, err)
	}
}

func TestRunImportsDropFolderWithoutDownload(t *testing.T) {
	dir := t.TempDir()
	db, _ := store.Open(dir)
	defer db.Close()
	in := filepath.Join(dir, "in")
	os.MkdirAll(in, 0o755)
	os.WriteFile(filepath.Join(in, "COTAHIST_D06112026.TXT"), daily(civil.Of(2026, 11, 6), "PETR4"), 0o644)
	os.WriteFile(filepath.Join(in, "notes.txt"), []byte("ignore me"), 0o644)
	rep, err := updater.Run(context.Background(), db, updater.Options{Dir: in})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Imports) != 1 || rep.Accepted != 1 {
		t.Fatalf("%+v", *rep)
	}
}
