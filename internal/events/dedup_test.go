package events_test

import (
	"strings"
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
	// A refiling of another act under a new protocol with a higher version
	// (PRD-F6 §6): version 2 replaces the closest version-1 line; the other
	// version-1 line (12% away) is left for review.
	e.db.Exec(`INSERT INTO event_documents(id, source, protocol, version, cnpj, company, category, link, status) VALUES (4, 'cvm_ipe', '400', 2, '33', 'X', 'Relatório Proventos', 'l', 'imported')`)
	for _, r := range []struct {
		doc   int64
		value int64
	}{{1, 100000000000}, {1, 112000000000}, {4, 100500000000}} {
		e.db.Exec(`INSERT INTO events(isin, type, approval_date, com_date, ex_date, value, currency, status, source, document_id, line_no, created_at)
			VALUES ('BRPETRACNOR1', 'provento_dinheiro', '2024-02-01', '2024-02-05', '2024-02-06', ?, 'R$', 'confirmado', 'cvm_ipe', ?, (SELECT COUNT(*) + 1 FROM events WHERE document_id = ?), 'now')`, r.value, r.doc, r.doc)
	}

	// Before anything is settled, the coverage says that refilings are
	// pending and that yields may be overstated.
	cov, err := e.ev.EventsCoverage(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cov.UnsettledActs != 1 || !strings.Contains(strings.Join(cov.KnownGaps, " "), "counted twice") {
		t.Errorf("coverage before dedup: acts=%d gaps=%q", cov.UnsettledActs, cov.KnownGaps)
	}
	// The dry run reports the same counts and changes nothing.
	before, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	pre, err := e.ev.PreviewDedup(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	if !pre.DryRun || pre.Groups != 1 || pre.Cancelled != 2 || pre.Refiled != 1 || pre.Revision != 1 || len(pre.Suspects) != 2 || len(before.Events) != len(after.Events) {
		t.Fatalf("dry run: %+v (live %d → %d)", *pre, len(before.Events), len(after.Events))
	}

	res, err := e.ev.Dedup(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.DryRun || res.Groups != 1 || res.Cancelled != 2 || res.Refiled != 1 || res.Revision != 2 {
		t.Fatalf("dedup: %+v", *res)
	}
	if len(res.Suspects) != 2 || res.Suspects[0].ValueA != "1.12000000000" || res.Suspects[0].ValueB != "1.00500000000" ||
		res.Suspects[1].ValueA != "0.29642143611" || res.Suspects[1].ValueB != "0.29642144000" {
		t.Errorf("near-duplicates: %+v", res.Suspects)
	}
	live, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	if len(live.Events) != 5 { // one kept of the triple + the two near-duplicates (left to a person) + 1.12 + 1.005
		t.Errorf("live events: %d", len(live.Events))
	}
	cancelled, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1", Statuses: []string{events.StatusCancelled}})
	if len(cancelled.Events) != 3 || cancelled.Events[0].SupersededBy == nil {
		t.Errorf("cancelled: %+v", cancelled.Events)
	}
	for _, ev := range cancelled.Events {
		if ev.ValueText == "1.00000000000" && (ev.SupersededBy == nil || ev.Revision == nil || *ev.Revision != 2) {
			t.Errorf("refiled line: %+v", ev)
		}
	}
	// Idempotent.
	again, _ := e.ev.Dedup(e.ctx)
	if again.Cancelled != 0 || again.Revision != 2 {
		t.Errorf("second dedup: %+v", *again)
	}
}

// Lines of one document are never duplicates of each other: equal
// installments (same value, different payment dates) are distinct
// distributions. An earlier Dedup cancelled them; the pass puts them back
// and no longer does it (PRD-F6 §14, 15/11/2026).
func TestDedupKeepsEqualInstallmentsOfOneDocument(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{4000, 4010, 4020, 4030})
	for _, doc := range []int64{1, 2} {
		e.db.Exec(`INSERT INTO event_documents(id, source, protocol, version, cnpj, company, category, link, status) VALUES (?, 'cvm_ipe', ?, 1, '33', 'X', 'Relatório Proventos', 'l', 'imported')`, doc, doc*100)
	}
	ins := func(doc, line int64, pay string) {
		e.db.Exec(`INSERT INTO events(isin, type, com_date, ex_date, payment_date, value, currency, status, source, document_id, line_no, created_at)
			VALUES ('BRPETRACNOR1', 'provento_dinheiro', '2024-01-03', '2024-01-04', ?, 31311000000, 'R$', 'confirmado', 'cvm_ipe', ?, ?, 'now')`, pay, doc, line)
	}
	// Document 1: two installments of the same value.
	ins(1, 1, "2024-02-20")
	ins(1, 2, "2024-03-20")
	live := func() int {
		lr, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
		return len(lr.Events)
	}
	res, err := e.ev.Dedup(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Groups != 0 || res.Cancelled != 0 || res.Restored != 0 || live() != 2 {
		t.Fatalf("equal installments of one document were touched: %+v live=%d", *res, live())
	}
	// Document 2 repeats both installments (a schedule refiling loaded before
	// the import learned to skip it): its lines go, document 1 keeps both.
	ins(2, 1, "2024-02-21")
	ins(2, 2, "2024-03-21")
	res, err = e.ev.Dedup(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Groups != 1 || res.Cancelled != 2 || live() != 2 {
		t.Fatalf("repeat in another document: %+v live=%d", *res, live())
	}
	lr, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	for _, ev := range lr.Events {
		if ev.DocumentID == nil || *ev.DocumentID != 1 {
			t.Errorf("survivor from the wrong document: %+v", ev)
		}
	}
	// The state the old pass left behind: the second installment cancelled as
	// a duplicate of the first. Dedup restores it, once.
	var first, second int64
	e.db.QueryRow(`SELECT MIN(id), MAX(id) FROM events WHERE document_id = 1`).Scan(&first, &second)
	e.db.Exec(`UPDATE events SET status = 'cancelado', superseded_by = ?, reason = ? WHERE id = ?`, first, "duplicate of event #1 (same ISIN, com date and value in another filing)", second)
	if live() != 1 {
		t.Fatalf("setup: live=%d", live())
	}
	pre, _ := e.ev.PreviewDedup(e.ctx)
	if pre.Restored != 1 || live() != 1 {
		t.Errorf("dry run: %+v live=%d", *pre, live())
	}
	res, err = e.ev.Dedup(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 1 || res.Cancelled != 0 || live() != 2 {
		t.Fatalf("restore: %+v live=%d", *res, live())
	}
	if again, _ := e.ev.Dedup(e.ctx); again.Restored != 0 || again.Cancelled != 0 || again.Revision != res.Revision {
		t.Errorf("not idempotent: %+v", *again)
	}
	// A line cancelled by a person stays cancelled, same document or not.
	if err := e.ev.Cancel(e.ctx, second, "wrong line"); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.ev.Dedup(e.ctx); again.Restored != 0 || live() != 1 {
		t.Errorf("manual cancellation undone: %+v live=%d", *again, live())
	}
}

// A person settles a pair the rule does not decide by declaring both events
// distinct (PRD-F6 §14): the pair leaves the review list and the coverage,
// is never paired by the refiling rule, and can be given back to the rules.
func TestReviewedPairIsNeitherListedNorPaired(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{4000, 4010, 4020, 4030})
	for _, d := range []struct {
		id      int64
		version int
	}{{1, 1}, {2, 2}} {
		e.db.Exec(`INSERT INTO event_documents(id, source, protocol, version, cnpj, company, category, link, status) VALUES (?, 'cvm_ipe', ?, ?, '33', 'X', 'Relatório Proventos', 'l', 'imported')`, d.id, d.id*100, d.version)
	}
	ins := func(isin string, doc int64, value int64, com string) int64 {
		r, err := e.db.Exec(`INSERT INTO events(isin, type, approval_date, com_date, ex_date, value, currency, status, source, document_id, line_no, created_at)
			VALUES (?, 'provento_dinheiro', '2024-02-01', ?, '2024-02-06', ?, 'R$', 'confirmado', 'cvm_ipe', ?, (SELECT COUNT(*) + 1 FROM events WHERE document_id = ?), 'now')`, isin, com, value, doc, doc)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	// Act A: version 1 says 1.20, version 2 says 0.60: 50% apart, the rule
	// leaves it for a person. Act B: 1.000 and 1.005, which the rule WOULD
	// pair as a refiling.
	a1 := ins("BRPETRACNOR1", 1, 120000000000, "2024-02-05")
	a2 := ins("BRPETRACNOR1", 2, 60000000000, "2024-02-05")
	b1 := ins("BRPETRACNOR1", 1, 100000000000, "2024-03-05")
	b2 := ins("BRPETRACNOR1", 2, 100500000000, "2024-03-05")
	other := ins("BRVALEACNOR0", 1, 50000000000, "2024-02-05")

	cov, _ := e.ev.EventsCoverage(e.ctx)
	if cov.UnsettledActs != 2 || cov.ReviewedPairs != 0 {
		t.Fatalf("coverage before: unsettled=%d reviewed=%d", cov.UnsettledActs, cov.ReviewedPairs)
	}
	pre, _ := e.ev.PreviewDedup(e.ctx)
	if pre.Refiled != 1 || len(pre.Suspects) != 1 || pre.Suspects[0].EventA != a1 || pre.Suspects[0].EventB != a2 {
		t.Fatalf("before the review: %+v", *pre)
	}

	// What is not a review.
	for name, err := range map[string]error{
		"no reason":       e.ev.MarkDistinct(e.ctx, a1, a2, " "),
		"same event":      e.ev.MarkDistinct(e.ctx, a1, a1, "r"),
		"different ISIN":  e.ev.MarkDistinct(e.ctx, a1, other, "r"),
		"unknown event":   e.ev.MarkDistinct(e.ctx, a1, 9999, "r"),
		"nothing to undo": e.ev.WithdrawDistinct(e.ctx, a1, a2, "r"),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	// Both pairs are declared distinct; the order of the ids does not matter.
	if err := e.ev.MarkDistinct(e.ctx, a2, a1, "dividend in one form, interest on equity in the other"); err != nil {
		t.Fatal(err)
	}
	if err := e.ev.MarkDistinct(e.ctx, b1, b2, "two distributions of almost the same value"); err != nil {
		t.Fatal(err)
	}
	if err := e.ev.MarkDistinct(e.ctx, a1, a2, "again"); err == nil {
		t.Error("marked twice")
	}
	res, err := e.ev.Dedup(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Refiled != 0 || res.Cancelled != 0 || len(res.Suspects) != 0 || res.Reviewed != 2 {
		t.Fatalf("after the review: %+v", *res)
	}
	live, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	if len(live.Events) != 4 {
		t.Errorf("a review must not change the events: %d live", len(live.Events))
	}
	cov, _ = e.ev.EventsCoverage(e.ctx)
	if cov.UnsettledActs != 0 || cov.ReviewedPairs != 2 || strings.Contains(strings.Join(cov.KnownGaps, " "), "counted twice") {
		t.Errorf("coverage after: unsettled=%d reviewed=%d gaps=%q", cov.UnsettledActs, cov.ReviewedPairs, cov.KnownGaps)
	}

	// Given back to the rules, the near pair is a refiling again.
	if err := e.ev.WithdrawDistinct(e.ctx, b2, b1, "read the wrong document"); err != nil {
		t.Fatal(err)
	}
	cov, _ = e.ev.EventsCoverage(e.ctx)
	if cov.UnsettledActs != 1 || cov.ReviewedPairs != 1 {
		t.Errorf("coverage after withdrawing: unsettled=%d reviewed=%d", cov.UnsettledActs, cov.ReviewedPairs)
	}
	res, _ = e.ev.Dedup(e.ctx)
	if res.Refiled != 1 || len(res.Suspects) != 0 || res.Reviewed != 1 {
		t.Errorf("after withdrawing: %+v", *res)
	}
	// A cancelled event cannot be half of a new review.
	if err := e.ev.MarkDistinct(e.ctx, b1, b2, "r"); err == nil {
		t.Error("review of a cancelled event accepted")
	}
}
