package query_test

import (
	"context"
	"errors"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
)

func TestSearchPaginationAndGroups(t *testing.T) {
	svc, im, dir := setup(t)
	d := civil.Of(2024, 1, 2)
	var qs []cotahist.Quote
	for _, tk := range []string{"AAAA3", "BBBB3", "CCCC3", "DDDD4", "EEEE11"} {
		qs = append(qs, cotahisttest.Cash(tk, d, 1000))
	}
	qs[3].Especi = "PN"
	qs[4].CodBDI, qs[4].Especi = "12", "CI"
	load(t, im, dir, "a.txt", qs...)
	ctx := context.Background()

	// Page through everything two at a time.
	var all []string
	cursor := ""
	pages := 0
	for {
		r, err := svc.SearchInstruments(ctx, query.SearchParams{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if r.Total != 5 {
			t.Errorf("total = %d", r.Total)
		}
		for _, in := range r.Instruments {
			all = append(all, in.CodNeg)
		}
		if r.NextCursor == "" {
			break
		}
		cursor = r.NextCursor
	}
	if pages != 3 || len(all) != 5 || all[0] != "AAAA3" || all[4] != "EEEE11" {
		t.Errorf("pages=%d all=%v", pages, all)
	}

	// Cursor from an older revision is rejected.
	r, _ := svc.SearchInstruments(ctx, query.SearchParams{Limit: 1})
	load(t, im, dir, "b.txt", cotahisttest.Cash("FFFF3", d, 1000))
	if _, err := svc.SearchInstruments(ctx, query.SearchParams{Limit: 1, Cursor: r.NextCursor}); !errors.Is(err, query.ErrRevisionChanged) {
		t.Errorf("want ErrRevisionChanged, got %v", err)
	}

	// Grouped: counts per BDI and especi, no instrument rows.
	g, err := svc.SearchInstruments(ctx, query.SearchParams{GroupBy: "codbdi,especi"})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Instruments) != 0 || g.Total != 6 {
		t.Errorf("grouped total=%d rows=%d", g.Total, len(g.Instruments))
	}
	want := map[string]int64{"02|ON": 4, "02|PN": 1, "12|CI": 1}
	for _, gr := range g.Groups {
		k := gr.CodBDI + "|" + gr.Especi
		if want[k] != gr.Instruments {
			t.Errorf("group %s = %d, want %d", k, gr.Instruments, want[k])
		}
		if gr.FirstDate != d || gr.LastDate != d {
			t.Errorf("group %s dates %s %s", k, gr.FirstDate, gr.LastDate)
		}
		delete(want, k)
	}
	if len(want) != 0 {
		t.Errorf("missing groups %v", want)
	}
	if _, err := svc.SearchInstruments(ctx, query.SearchParams{GroupBy: "nomres"}); err == nil {
		t.Error("bad group_by accepted")
	}
}

func TestStatus(t *testing.T) {
	svc, im, dir := setup(t)
	ctx := context.Background()
	st, err := svc.Status(ctx, civil.Of(2026, 11, 8))
	if err != nil || st.Observations != 0 || st.Revision != 0 {
		t.Fatalf("empty: %+v %v", st, err)
	}
	fri := civil.Of(2026, 11, 6)
	load(t, im, dir, "a.txt", cotahisttest.Cash("PETR4", fri, 1000))
	load(t, im, dir, "b.txt", cotahisttest.Cash("PETR4", fri, 1001)) // conflict
	st, err = svc.Status(ctx, civil.Of(2026, 11, 10))                // Tuesday
	if err != nil {
		t.Fatal(err)
	}
	if st.LastDate != fri || st.WeekdaysBehind != 2 || st.OpenConflicts != 1 || st.Imports != 2 || st.Revision != 1 || st.LastImportAt == "" {
		t.Errorf("status %+v", *st)
	}
}
