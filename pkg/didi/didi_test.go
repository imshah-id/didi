package didi_test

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
	"github.com/phbpx/didi/pkg/didi"
)

// The facade is what the future platform compiles against: open a data
// directory, read a series, compute indicators, never touch internals.
func TestFacade(t *testing.T) {
	dir := t.TempDir()
	// Seed through the admin path (CLI equivalent).
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	qs := []cotahist.Quote{
		cotahisttest.Cash("PETR4", civil.Of(2024, 1, 2), 10000),
		cotahisttest.Cash("PETR4", civil.Of(2024, 1, 3), 11000),
	}
	p := filepath.Join(dir, "q.txt")
	os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644)
	if _, err := ingest.New(db).ImportFile(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	db.Close()

	c, err := didi.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	if rev, _ := c.Revision(ctx); rev != 1 {
		t.Errorf("revision %d", rev)
	}
	page, err := c.History(ctx, didi.HistoryParams{InstrumentFilter: didi.InstrumentFilter{CodNeg: "PETR4"}})
	if err != nil || len(page.Items) != 2 || page.Items[1].Close != 11000 {
		t.Fatalf("history: %v %+v", err, page)
	}
	ind, err := c.Indicators(ctx, didi.IndicatorParams{CodNeg: "PETR4", Source: "raw"})
	if err != nil || ind.Summary.TotalReturn < 0.0999 || ind.Summary.TotalReturn > 0.1001 {
		t.Fatalf("indicators: %v %+v", err, ind)
	}
	if _, err := c.Events(ctx, didi.EventsParams{CodNeg: "PETR4"}); err != nil {
		t.Error(err)
	}
	if st, err := c.Status(ctx); err != nil || st.Observations != 2 {
		t.Errorf("status: %v %+v", err, st)
	}
	if d, err := didi.ParseDate("20240102"); err != nil || d != civil.Of(2024, 1, 2) {
		t.Errorf("ParseDate: %s %v", d, err)
	}
	// Opening via DIDI_HOME.
	t.Setenv("DIDI_HOME", dir)
	c2, err := didi.Open("")
	if err != nil || c2.Dir() != dir {
		t.Fatalf("open via env: %v", err)
	}
	c2.Close()
}
