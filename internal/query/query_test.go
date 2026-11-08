package query_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

func setup(t *testing.T) (*query.Service, *ingest.Importer, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return query.New(db), ingest.New(db), dir
}

func load(t *testing.T, im *ingest.Importer, dir, name string, quotes ...cotahist.Quote) *ingest.Result {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), quotes), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := im.ImportFile(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// days returns n consecutive weekdays from 2024-01-02.
func days(n int) []civil.Date {
	out := make([]civil.Date, 0, n)
	d := civil.Of(2024, 1, 2).Time()
	for len(out) < n {
		if wd := d.Weekday(); wd != 0 && wd != 6 {
			out = append(out, civil.Of(d.Year(), d.Month(), d.Day()))
		}
		d = d.AddDate(0, 0, 1)
	}
	return out
}

func TestHistoryRangeOrderAndValues(t *testing.T) {
	svc, im, dir := setup(t)
	ds := days(5)
	var qs []cotahist.Quote
	for i, d := range ds {
		qs = append(qs, cotahisttest.Cash("PETR4", d, dec.Cents(4000+i)))
	}
	qs = append(qs, cotahisttest.Cash("VALE3", ds[0], 7000))
	load(t, im, dir, "a.txt", qs...)

	ctx := context.Background()
	page, err := svc.History(ctx, query.HistoryParams{
		InstrumentFilter: query.InstrumentFilter{CodNeg: "petr4"},
		From:             ds[1], To: ds[3],
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Instruments) != 1 || page.Revision != 1 {
		t.Fatalf("instruments=%d rev=%d", len(page.Instruments), page.Revision)
	}
	if len(page.Items) != 3 {
		t.Fatalf("items = %d, want 3 (inclusive bounds)", len(page.Items))
	}
	for i, o := range page.Items {
		if o.TradeDate != ds[i+1] || o.Close != dec.Cents(4001+i) || o.CodNeg != "PETR4" {
			t.Errorf("item %d = %s %s %s", i, o.TradeDate, o.CodNeg, o.Close)
		}
	}
	if page.Items[0].ModRef != "R$" || page.Items[0].FatCot != 1 {
		t.Errorf("context lost: %+v", page.Items[0])
	}
	if len(page.Notes) == 0 {
		t.Error("notes missing")
	}
	if page.NextCursor != "" {
		t.Error("unexpected cursor")
	}
}

func TestHistoryUnknownAndEmpty(t *testing.T) {
	svc, im, dir := setup(t)
	ds := days(2)
	load(t, im, dir, "a.txt", cotahisttest.Cash("PETR4", ds[0], 4000))
	ctx := context.Background()

	page, err := svc.History(ctx, query.HistoryParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "XXXX9"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Instruments) != 0 || len(page.Items) != 0 {
		t.Errorf("unknown ticker: %+v", page)
	}

	page, err = svc.History(ctx, query.HistoryParams{
		InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}, From: ds[1], To: ds[1]})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Instruments) != 1 || len(page.Items) != 0 {
		t.Errorf("known ticker, empty range: instruments=%d items=%d", len(page.Instruments), len(page.Items))
	}

	if _, err := svc.History(ctx, query.HistoryParams{
		InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}, From: ds[1], To: ds[0]}); err == nil {
		t.Error("inverted range accepted")
	}
}

func TestPaginationRecomposesAndDetectsRevisionChange(t *testing.T) {
	svc, im, dir := setup(t)
	ds := days(7)
	var qs []cotahist.Quote
	for _, d := range ds {
		qs = append(qs, cotahisttest.Cash("PETR4", d, 4000), cotahisttest.Cash("VALE3", d, 7000))
	}
	load(t, im, dir, "a.txt", qs...)
	ctx := context.Background()

	// Two BDIs of the same ticker on the same date must both come through.
	var all []query.Observation
	cursor := ""
	pages := 0
	for {
		p, err := svc.History(ctx, query.HistoryParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}, Limit: 3, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		all = append(all, p.Items...)
		if p.NextCursor == "" {
			break
		}
		cursor = p.NextCursor
	}
	if len(all) != 7 || pages != 3 {
		t.Fatalf("got %d items in %d pages", len(all), pages)
	}
	seen := map[string]bool{}
	for _, o := range all {
		k := o.TradeDate.String()
		if seen[k] {
			t.Errorf("repeated %s", k)
		}
		seen[k] = true
	}

	// A cursor from revision 1 is rejected after new data lands.
	p, err := svc.History(ctx, query.HistoryParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	load(t, im, dir, "b.txt", cotahisttest.Cash("PETR4", civil.Of(2024, 2, 1), 4100))
	_, err = svc.History(ctx, query.HistoryParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}, Limit: 2, Cursor: p.NextCursor})
	if !errors.Is(err, query.ErrRevisionChanged) {
		t.Errorf("want ErrRevisionChanged, got %v", err)
	}
	if _, err := svc.History(ctx, query.HistoryParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}, Cursor: "garbage"}); !errors.Is(err, query.ErrBadCursor) {
		t.Errorf("want ErrBadCursor, got %v", err)
	}
}

func TestSearchLatestCoverage(t *testing.T) {
	svc, im, dir := setup(t)
	ds := days(3)
	frac := cotahisttest.Cash("PETR4F", ds[0], 4000)
	frac.CodBDI = "96"
	fii := cotahisttest.Cash("HGLG11", ds[0], 16000)
	fii.CodBDI = "12"
	fii.NomRes = "FII CSHG LOG"
	fii.Especi = "CI"
	load(t, im, dir, "a.txt",
		cotahisttest.Cash("PETR4", ds[0], 4000), cotahisttest.Cash("PETR4", ds[2], 4200),
		cotahisttest.Cash("PETR3", ds[0], 3900),
		frac, fii,
	)
	ctx := context.Background()

	sr, err := svc.SearchInstruments(ctx, query.SearchParams{Text: "petr"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sr.Instruments) != 3 {
		t.Errorf("search petr = %d", len(sr.Instruments))
	}
	sr, _ = svc.SearchInstruments(ctx, query.SearchParams{Text: "petr", CodBDI: "02"})
	if len(sr.Instruments) != 2 {
		t.Errorf("search petr bdi 02 = %d", len(sr.Instruments))
	}
	sr, _ = svc.SearchInstruments(ctx, query.SearchParams{Text: "cshg"})
	if len(sr.Instruments) != 1 || sr.Instruments[0].CodNeg != "HGLG11" {
		t.Errorf("search by name = %+v", sr.Instruments)
	}
	sr, _ = svc.SearchInstruments(ctx, query.SearchParams{Text: "BRPETRACNOR1"})
	if len(sr.Instruments) != 3 { // PETR4, PETR3 and PETR4F share the synthetic ISIN
		t.Errorf("search by isin = %d", len(sr.Instruments))
	}

	lr, err := svc.Latest(ctx, []string{"PETR4", "NOPE3", "petr4"}, query.InstrumentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(lr.Quotes) != 1 || lr.Quotes[0].Latest.TradeDate != ds[2] || lr.Quotes[0].Latest.Close != 4200 {
		t.Errorf("latest = %+v", lr.Quotes)
	}
	if len(lr.NotFound) != 1 || lr.NotFound[0] != "NOPE3" {
		t.Errorf("not found = %v", lr.NotFound)
	}

	cr, err := svc.Coverage(ctx, query.CoverageParams{Granularity: query.ByMonth})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Instruments != 4 || cr.Observations != 5 || cr.FirstDate != ds[0] || cr.LastDate != ds[2] {
		t.Errorf("coverage = %+v", *cr)
	}
	if len(cr.Buckets) != 1 || cr.Buckets[0].Period != "2024-01" || cr.Buckets[0].Count != 5 {
		t.Errorf("buckets = %+v", cr.Buckets)
	}
	cr, _ = svc.Coverage(ctx, query.CoverageParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}})
	if len(cr.PerInstrument) != 1 || cr.PerInstrument[0].Buckets[0].Count != 2 {
		t.Errorf("per instrument = %+v", cr.PerInstrument)
	}

	ir, err := svc.ListImports(ctx, query.ImportsParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ir.Imports) != 1 || ir.Imports[0].Accepted != 5 || ir.Imports[0].Status != "completed" {
		t.Errorf("imports = %+v", ir.Imports)
	}
}

func TestConflictsListed(t *testing.T) {
	svc, im, dir := setup(t)
	d := civil.Of(2024, 1, 2)
	load(t, im, dir, "a.txt", cotahisttest.Cash("PETR4", d, 4000))
	rb := load(t, im, dir, "b.txt", cotahisttest.Cash("PETR4", d, 4001))
	cs, err := svc.ListConflicts(context.Background(), query.ConflictsParams{ImportID: rb.ImportID})
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].CodNeg != "PETR4" || cs[0].TradeDate != d || len(cs[0].Incoming) == 0 {
		t.Fatalf("conflicts = %+v", cs)
	}
	ir, _ := svc.ListImports(context.Background(), query.ImportsParams{})
	if ir.Imports[0].OpenConflicts != 1 {
		t.Errorf("open conflicts on import = %d", ir.Imports[0].OpenConflicts)
	}
}
