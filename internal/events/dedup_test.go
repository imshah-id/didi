package events_test

import (
	"testing"

	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// A company re-files the form with the same proventos (schedule update):
// the repeated lines must not become new events.
func TestRepeatedFilingIsDuplicateNotNewEvent(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{4000, 4010, 4020, 4030})
	com := civil.Of(2024, 1, 3)
	ff := &fakeFetcher{docs: map[string][]byte{
		link("100", 1): report("1000", 1, "BRPETRACNOR1", "0,50000000000", com),
		link("300", 1): report("3000", 1, "BRPETRACNOR1", "0,50000000000", com), // another protocol, same event
		link("400", 1): report("4000", 1, "BRPETRACNOR1", "0,75000000000", com), // different value: a second provento
	}}
	e.ev.ImportIndex(e.ctx, e.indexZip("ipe.zip", idxRow{"100", 1, "PETROBRAS", "33"}, idxRow{"300", 1, "PETROBRAS", "33"}, idxRow{"400", 1, "PETROBRAS", "33"}))
	pr, err := e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if err != nil {
		t.Fatal(err)
	}
	if pr.Imported != 3 || pr.EventsCreated != 2 || pr.EventsDuplicate != 1 {
		t.Fatalf("process: %+v", *pr)
	}
	lr, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	if len(lr.Events) != 2 {
		t.Errorf("events: %+v", lr.Events)
	}
	docs, _ := e.ev.Documents(e.ctx, events.DocImported, 10)
	noted := 0
	for _, d := range docs {
		if d.Note != "" {
			noted++
		}
	}
	if noted != 1 {
		t.Errorf("documents noted as repeating: %d", noted)
	}
	// Adjustment applies each distinct event once: f = (40.10 - 0.50 - 0.75) / 40.10.
	adj, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(adj.EventsUsed) != 2 || adj.Items[0].Factor != "0.9688279302" {
		t.Errorf("adjusted: used=%d factor=%s", len(adj.EventsUsed), adj.Items[0].Factor)
	}
}

// Dedup cleans a base loaded before the import skipped repeated filings.
func TestDedupExistingBase(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{4000, 4010, 4020, 4030})
	com := civil.Of(2024, 1, 3)
	// Force duplicates by inserting directly (the import no longer does it).
	for _, doc := range []int64{1, 2, 3} {
		e.db.Exec(`INSERT INTO event_documents(id, source, protocol, version, cnpj, company, category, link, status) VALUES (?, 'cvm_ipe', ?, 1, '33', 'X', 'Relatório Proventos', 'l', 'imported')`, doc, doc*100)
		e.db.Exec(`INSERT INTO events(isin, type, com_date, ex_date, value, currency, status, source, document_id, line_no, created_at)
			VALUES ('BRPETRACNOR1', 'provento_dinheiro', ?, '2024-01-04', 50000000000, 'R$', 'confirmado', 'cvm_ipe', ?, 1, 'now')`, com.String(), doc)
	}
	// A near-duplicate: same ISIN/com/payment, value off by 1e-11.
	e.db.Exec(`INSERT INTO events(isin, type, com_date, ex_date, payment_date, value, currency, status, source, document_id, line_no, created_at)
		VALUES ('BRPETRACNOR1', 'provento_dinheiro', ?, '2024-01-04', '2024-02-01', 29642143611, 'R$', 'confirmado', 'cvm_ipe', 1, 2, 'now')`, com.String())
	e.db.Exec(`INSERT INTO events(isin, type, com_date, ex_date, payment_date, value, currency, status, source, document_id, line_no, created_at)
		VALUES ('BRPETRACNOR1', 'provento_dinheiro', ?, '2024-01-04', '2024-02-01', 29642144000, 'R$', 'confirmado', 'cvm_ipe', 2, 2, 'now')`, com.String())

	res, err := e.ev.Dedup(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Groups != 1 || res.Cancelled != 2 || res.Revision != 2 {
		t.Fatalf("dedup: %+v", *res)
	}
	if len(res.Suspects) != 1 || res.Suspects[0].ValueA != "0.29642143611" || res.Suspects[0].ValueB != "0.29642144000" {
		t.Errorf("near-duplicates: %+v", res.Suspects)
	}
	live, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	if len(live.Events) != 3 { // one kept of the triple + the two near-duplicates (left to a person)
		t.Errorf("live events: %d", len(live.Events))
	}
	cancelled, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1", Statuses: []string{events.StatusCancelled}})
	if len(cancelled.Events) != 2 || cancelled.Events[0].SupersededBy == nil {
		t.Errorf("cancelled: %+v", cancelled.Events)
	}
	// Idempotent.
	again, _ := e.ev.Dedup(e.ctx)
	if again.Cancelled != 0 || again.Revision != 2 {
		t.Errorf("second dedup: %+v", *again)
	}
}
