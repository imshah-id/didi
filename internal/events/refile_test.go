package events_test

import (
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/proventos/proventostest"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// reportLines builds a multi-line form for one act (approval = com − 7).
func reportLines(protocol string, version int, com civil.Date, values ...string) []byte {
	spec := proventostest.Default()
	spec.Protocol = protocol
	spec.Version = version
	spec.ApprovalDate = com.AddDays(-7)
	spec.ComDate = com
	spec.LinkedDocText = "Aviso aos Acionistas Dividendos"
	spec.Lines = nil
	for _, v := range values {
		spec.Lines = append(spec.Lines, proventostest.LineSpec{ISIN: "BRPETRACNOR1", Value: v, BasePeriod: "Anual", FiscalYear: "2023", Updated: "Não", PaymentForm: "A Vista", PaymentDate: com.AddDays(20)})
	}
	return proventostest.PDF(spec)
}

// A company refiles the proventos form of the same act under a new protocol
// with a higher version and corrected values (PRD-F6 §6): each corrected
// line replaces the closest earlier one; a separate form of the same day
// with the same version is left alone; a lower version arriving later is
// born cancelled.
func TestRefilingUnderNewProtocolReplacesClosestLine(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{4000, 4010, 4020, 4030})
	com := civil.Of(2024, 1, 3)
	ff := &fakeFetcher{docs: map[string][]byte{
		link("100", 1): reportLines("1000", 1, com, "0,50000000000", "0,30000000000"), // the act, first filing
		link("200", 1): reportLines("2000", 1, com, "0,52000000000"),                  // another form of the same day, same version
		link("300", 2): reportLines("3000", 2, com, "0,50500000000", "0,30000000000", "0,90000000000"),
		link("90", 1):  reportLines("900", 1, com, "0,89500000000"), // an older version imported after the newer one
	}}
	e.ev.ImportIndex(e.ctx, e.indexZip("ipe1.zip", idxRow{"100", 1, "PETROBRAS", "33"}, idxRow{"200", 1, "PETROBRAS", "33"}))
	pr, err := e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if err != nil {
		t.Fatal(err)
	}
	if pr.EventsCreated != 3 || pr.EventsRefiled != 0 {
		t.Fatalf("first filings: %+v", *pr)
	}
	rev1, _ := store.Revision(e.ctx, e.db)

	// The refiling: 0.505 corrects 0.50, 0.30 repeats, 0.90 is new.
	e.ev.ImportIndex(e.ctx, e.indexZip("ipe2.zip", idxRow{"300", 2, "PETROBRAS", "33"}))
	pr, err = e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if err != nil {
		t.Fatal(err)
	}
	if pr.Imported != 1 || pr.EventsCreated != 2 || pr.EventsDuplicate != 1 || pr.EventsRefiled != 1 || pr.EventsCancelled != 0 || pr.Revision != rev1+1 {
		t.Fatalf("refiling: %+v", *pr)
	}
	live, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	var values []string
	var newID, newSupersedes int64
	for _, ev := range live.Events {
		values = append(values, ev.ValueText)
		if ev.ValueText == "0.50500000000" {
			newID = ev.ID
			if ev.SupersedesID != nil {
				newSupersedes = *ev.SupersedesID
			}
		}
	}
	if got := strings.Join(values, " "); got != "0.50000000000 0.30000000000 0.52000000000 0.50500000000 0.90000000000"[14:] {
		t.Errorf("live values: %s", got)
	}
	cancelled, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1", Statuses: []string{events.StatusCancelled}})
	if len(cancelled.Events) != 1 || cancelled.Events[0].ValueText != "0.50000000000" || cancelled.Events[0].SupersededBy == nil || *cancelled.Events[0].SupersededBy != newID {
		t.Fatalf("cancelled: %+v", cancelled.Events)
	}
	if newSupersedes != cancelled.Events[0].ID {
		t.Errorf("supersedes_id of the refiled line = %d, want %d", newSupersedes, cancelled.Events[0].ID)
	}
	if !strings.Contains(cancelled.Events[0].Reason, "restated in form version 2 under protocol 300 (value 0.50000000000 → 0.50500000000)") {
		t.Errorf("reason: %s", cancelled.Events[0].Reason)
	}
	docs, _ := e.ev.Documents(e.ctx, events.DocImported, 10)
	noted := ""
	for _, d := range docs {
		if d.Protocol == "300" {
			noted = d.Note
		}
	}
	if noted != "1 of 3 line(s) repeat events already imported from an earlier filing; 1 event(s) replaced as a refiling of the same act" {
		t.Errorf("document note: %q", noted)
	}

	// Dedup has nothing left to decide, except the separate same-day form
	// (0.52, version 1): its closest refiled line is already taken by 0.50.
	dd, err := e.ev.Dedup(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if dd.Cancelled != 0 || dd.Refiled != 0 || dd.Revision != rev1+1 || len(dd.Suspects) != 1 {
		t.Fatalf("dedup: %+v", *dd)
	}
	if s := dd.Suspects[0]; s.ValueA != "0.52000000000" || s.ValueB != "0.50500000000" || !strings.Contains(s.Note, "version 1 → 2") {
		t.Errorf("suspect: %+v", s)
	}

	// Backfill: an older version of the act arrives after the newer one.
	e.ev.ImportIndex(e.ctx, e.indexZip("ipe3.zip", idxRow{"90", 1, "PETROBRAS", "33"}))
	pr, err = e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if err != nil {
		t.Fatal(err)
	}
	if pr.EventsCreated != 1 || pr.EventsRefiled != 1 {
		t.Fatalf("backfill: %+v", *pr)
	}
	live, _ = e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	if len(live.Events) != 4 {
		t.Errorf("live after backfill: %d", len(live.Events))
	}
	born, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1", Statuses: []string{events.StatusCancelled}})
	if len(born.Events) != 2 {
		t.Fatalf("cancelled after backfill: %+v", born.Events)
	}
	for _, ev := range born.Events {
		if ev.ValueText == "0.89500000000" && (ev.SupersededBy == nil || !strings.Contains(ev.Reason, "0.90000000000")) {
			t.Errorf("born cancelled: %+v", ev)
		}
	}
	// The adjustment uses the four live lines once each.
	adj, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(adj.EventsUsed) != 4 {
		t.Errorf("events used: %d", len(adj.EventsUsed))
	}
}
