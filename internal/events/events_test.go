package events_test

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/pdftext"
	"github.com/phbpx/didi/internal/pdftext/pdftexttest"
	"github.com/phbpx/didi/internal/proventos/proventostest"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

type env struct {
	t   *testing.T
	dir string
	db  *store.DB
	ev  *events.Service
	qs  *query.Service
	ctx context.Context
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &env{t: t, dir: dir, db: db, ev: events.New(db), qs: query.New(db), ctx: context.Background()}
}

// seedQuotes loads a PETR4 series: n weekdays from start with the given
// closes (cents). ISIN from cotahisttest.Cash: BRPETRACNOR1.
func (e *env) seedQuotes(name string, start civil.Date, closes []dec.Cents) {
	e.t.Helper()
	var qs []cotahist.Quote
	d := start
	for _, c := range closes {
		for d.IsWeekend() {
			d = d.AddDays(1)
		}
		q := cotahisttest.Cash("PETR4", d, c)
		q.PreAbe = c
		qs = append(qs, q)
		d = d.AddDays(1)
	}
	p := filepath.Join(e.dir, name)
	if err := os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if _, err := ingest.New(e.db).ImportFile(e.ctx, p); err != nil {
		e.t.Fatal(err)
	}
}

// indexZip writes an IPE index with the given proventos rows (protocol, version, company, cnpj).
type idxRow struct {
	protocol string
	version  int
	company  string
	cnpj     string
}

func (e *env) indexZip(name string, rows ...idxRow) string {
	e.t.Helper()
	var sb strings.Builder
	sb.WriteString("CNPJ_Companhia;Nome_Companhia;Codigo_CVM;Data_Referencia;Categoria;Tipo;Especie;Assunto;Data_Entrega;Tipo_Apresentacao;Protocolo_Entrega;Versao;Link_Download\r\n")
	for _, r := range rows {
		fmt.Fprintf(&sb, "%s;%s;1;2024-01-02;Relat\xf3rio Proventos;;;;2024-01-03;AP;;%d;https://cvm.test/doc?numProtocolo=%s&numSequencia=9&numVersao=%d\r\n",
			r.cnpj, r.company, r.version, r.protocol, r.version)
	}
	sb.WriteString("00;OTHER;1;2024-01-02;Fato Relevante;;;;2024-01-03;AP;123;1;https://cvm.test/x\r\n")
	p := filepath.Join(e.dir, name)
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("ipe_cia_aberta_2024.csv")
	w.Write([]byte(sb.String()))
	zw.Close()
	f.Close()
	return p
}

// fakeFetcher serves PDF bytes by link.
type fakeFetcher struct {
	docs  map[string][]byte
	calls int
}

func link(protocol string, version int) string {
	return fmt.Sprintf("https://cvm.test/doc?numProtocolo=%s&numSequencia=9&numVersao=%d", protocol, version)
}

func (f *fakeFetcher) FetchDocument(_ context.Context, lnk, dst string) (bool, error) {
	f.calls++
	b, ok := f.docs[lnk]
	if !ok {
		return false, nil
	}
	os.MkdirAll(filepath.Dir(dst), 0o755)
	return true, os.WriteFile(dst, b, 0o644)
}

func report(protocol string, version int, isin, value string, com civil.Date) []byte {
	spec := proventostest.Default()
	spec.Protocol = protocol
	spec.Version = version
	spec.ApprovalDate = com.AddDays(-7)
	spec.ComDate = com
	spec.Lines = []proventostest.LineSpec{{ISIN: isin, Value: value, BasePeriod: "Anual", FiscalYear: "2023", Updated: "Não", PaymentForm: "A Vista", PaymentDate: com.AddDays(20)}}
	spec.LinkedDocText = "Aviso aos Acionistas Dividendos"
	return proventostest.PDF(spec)
}

func TestImportIndexAndDocuments(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{4000, 4010, 4020, 4030, 4040})
	com := civil.Of(2024, 1, 3)

	zp := e.indexZip("ipe1.zip", idxRow{"100", 1, "PETROBRAS", "33.000.167/0001-01"}, idxRow{"200", 1, "ORPHAN CO", "00.000.000/0001-00"})
	ir, err := e.ev.ImportIndex(e.ctx, zp)
	if err != nil {
		t.Fatal(err)
	}
	if ir.Status != "completed" || ir.Rows != 3 || ir.Proventos != 2 || ir.NewDocs != 2 {
		t.Fatalf("index: %+v", *ir)
	}
	ir2, _ := e.ev.ImportIndex(e.ctx, zp)
	if ir2.Status != "noop" {
		t.Errorf("reimport = %s", ir2.Status)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, "originals", "cvm")); len(entries) != 1 {
		t.Errorf("index original not preserved: %d", len(entries))
	}

	ff := &fakeFetcher{docs: map[string][]byte{
		link("100", 1): report("1000", 1, "BRPETRACNOR1", "0,50000000000", com),
		link("200", 1): report("2000", 1, "BRXXXXACNOR9", "1,00000000000", com),
	}}
	pr, err := e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if err != nil {
		t.Fatal(err)
	}
	// Revision: 1 from the quotes, +1 per document that created events.
	if pr.Fetched != 2 || pr.Imported != 2 || pr.EventsCreated != 2 || pr.Orphans != 1 || pr.Pending != 0 || pr.Revision != 3 {
		t.Fatalf("process: %+v", *pr)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, "originals", "cvm")); len(entries) != 3 {
		t.Errorf("pdfs not preserved: %d", len(entries))
	}

	lr, err := e.ev.List(e.ctx, events.ListParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(lr.Events) != 1 {
		t.Fatalf("events for PETR4: %+v", lr.Events)
	}
	ev := lr.Events[0]
	if ev.ISIN != "BRPETRACNOR1" || ev.Type != events.TypeDividend || ev.Status != events.StatusConfirmed || ev.ValueText != "0.50000000000" ||
		ev.ComDate != com || ev.ExDate != civil.Of(2024, 1, 4) || !ev.ExDateDerived || ev.PaymentDate != com.AddDays(20) {
		t.Errorf("event: %+v", ev)
	}
	if lr2, _ := e.ev.List(e.ctx, events.ListParams{CodNeg: "NOPE3"}); len(lr2.Events) != 0 || len(lr2.ISINs) != 0 {
		t.Errorf("unknown ticker: %+v", lr2)
	}

	// Second run: nothing to do, no refetch.
	ff.calls = 0
	pr, _ = e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if pr.Considered != 0 || ff.calls != 0 {
		t.Errorf("second run: %+v calls=%d", *pr, ff.calls)
	}

	cov, err := e.ev.EventsCoverage(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cov.Orphans != 1 || cov.FirstComDate != com || len(cov.Documents) == 0 || len(cov.IndexImports) != 2 {
		t.Errorf("coverage: %+v", *cov)
	}
	// PRD-F12 §5: the FII/BDR/ETF gap points at the manual import instead of
	// declaring those instruments out of scope.
	gaps := strings.Join(cov.KnownGaps, " ")
	if !strings.Contains(gaps, "import-csv") || strings.Contains(gaps, "out of scope") {
		t.Errorf("known_gaps should name the CSV import path: %q", cov.KnownGaps)
	}
}

func TestReapresentationSupersedes(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{4000, 4010, 4020, 4030})
	com := civil.Of(2024, 1, 3)
	ff := &fakeFetcher{docs: map[string][]byte{
		link("100", 1): report("1000", 1, "BRPETRACNOR1", "0,50000000000", com),
		link("100", 2): report("1000", 2, "BRPETRACNOR1", "0,55000000000", com),
	}}
	e.ev.ImportIndex(e.ctx, e.indexZip("ipe1.zip", idxRow{"100", 1, "PETROBRAS", "33"}))
	if _, err := e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff}); err != nil {
		t.Fatal(err)
	}
	rev1, _ := store.Revision(e.ctx, e.db)

	ir, _ := e.ev.ImportIndex(e.ctx, e.indexZip("ipe2.zip", idxRow{"100", 2, "PETROBRAS", "33"}))
	if ir.NewDocs != 1 || ir.Superseded != 0 { // v1 is imported, so it is superseded only after v2 imports
		t.Errorf("index v2: %+v", *ir)
	}
	pr, err := e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if err != nil {
		t.Fatal(err)
	}
	if pr.Imported != 1 || pr.EventsCreated != 1 || pr.EventsCancelled != 1 || pr.Revision != rev1+1 {
		t.Fatalf("process v2: %+v", *pr)
	}
	open, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	if len(open.Events) != 1 || open.Events[0].ValueText != "0.55000000000" || open.Events[0].SupersedesID == nil {
		t.Errorf("open events: %+v", open.Events)
	}
	all, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1", Statuses: []string{events.StatusCancelled}})
	if len(all.Events) != 1 || all.Events[0].SupersededBy == nil || *all.Events[0].SupersededBy != open.Events[0].ID {
		t.Errorf("cancelled: %+v", all.Events)
	}
	docs, _ := e.ev.Documents(e.ctx, events.DocSuperseded, 10)
	if len(docs) != 1 || docs[0].Version != 1 {
		t.Errorf("superseded docs: %+v", docs)
	}
}

func TestPendingAndUnavailable(t *testing.T) {
	e := newEnv(t)
	junk := pdftexttest.Build([]pdftext.Word{{Page: 1, X: 100, Y: 700, Size: 10, Text: "ANEXO 5.3.1 DO MANUAL DO EMISSOR"}})
	ff := &fakeFetcher{docs: map[string][]byte{link("300", 1): junk}} // 400 missing
	e.ev.ImportIndex(e.ctx, e.indexZip("ipe.zip", idxRow{"300", 1, "FREEFORM CO", "1"}, idxRow{"400", 1, "GHOST CO", "2"}))
	pr, err := e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if err != nil {
		t.Fatal(err)
	}
	if pr.Pending != 1 || pr.Unavailable != 1 || pr.EventsCreated != 0 || pr.Revision != 0 {
		t.Fatalf("process: %+v", *pr)
	}
	pend, _ := e.ev.Documents(e.ctx, events.DocPending, 10)
	if len(pend) != 1 || !strings.Contains(pend[0].Note, "header labels") {
		t.Errorf("pending: %+v", pend)
	}
	un, _ := e.ev.Documents(e.ctx, events.DocUnavailable, 10)
	if len(un) != 1 {
		t.Errorf("unavailable: %+v", un)
	}
	// A document that could not be read is a gap the coverage declares.
	if cov, _ := e.ev.EventsCoverage(e.ctx); !strings.Contains(strings.Join(cov.KnownGaps, " "), "1 CVM document(s) could not be read") {
		t.Errorf("coverage does not declare the pending document: %q", cov.KnownGaps)
	}
	// Unavailable documents are retried on the next run.
	ff.docs[link("400", 1)] = report("4000", 1, "BRGHSTACNOR1", "1,00000000000", civil.Of(2024, 1, 3))
	pr, _ = e.ev.ProcessDocuments(e.ctx, events.ProcessOptions{Fetcher: ff})
	if pr.Imported != 1 || pr.EventsCreated != 1 {
		t.Errorf("retry: %+v", *pr)
	}
}

func TestDetectorConfirmAndAdjustSplit(t *testing.T) {
	e := newEnv(t)
	// 30 days at ~40.00, then a 1:10 split: 4.00 onwards for 30 days.
	var closes []dec.Cents
	for i := 0; i < 30; i++ {
		closes = append(closes, 4000+dec.Cents(i))
	}
	for i := 0; i < 30; i++ {
		closes = append(closes, 400+dec.Cents(i))
	}
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), closes)

	props, err := e.ev.Detect(e.ctx, events.DetectParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(props) != 1 {
		t.Fatalf("proposals: %+v", props)
	}
	p := props[0]
	if p.Type != events.TypeSplit || p.Label != "1:10" || p.FactorNum == nil || *p.FactorNum != 10 || *p.FactorDen != 1 || p.Existing || p.ISIN != "BRPETRACNOR1" {
		t.Errorf("proposal: %+v", p)
	}
	again, _ := e.ev.Detect(e.ctx, events.DetectParams{CodNeg: "PETR4"})
	if len(again) != 1 || !again[0].Existing || again[0].EventID != p.EventID {
		t.Errorf("re-run duplicated: %+v", again)
	}
	if rev, _ := store.Revision(e.ctx, e.db); rev != 1 {
		t.Errorf("proposal bumped revision to %d", rev)
	}

	// Proposals do not adjust.
	adj, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(adj.EventsUsed) != 0 || adj.Items[0].Factor != "1.0000000000" {
		t.Errorf("proposal applied: %+v", adj.EventsUsed)
	}

	if _, err := e.ev.Confirm(e.ctx, p.EventID, events.Change{}); err == nil {
		t.Error("confirm without reason accepted")
	}
	ev, err := e.ev.Confirm(e.ctx, p.EventID, events.Change{Reason: "AGE de 2024-02-05 aprovou desdobramento 1:10"})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Status != events.StatusConfirmed || ev.Source != events.SourceManual {
		t.Errorf("confirmed: %+v", ev)
	}
	rev, _ := store.Revision(e.ctx, e.db)
	if rev != 2 {
		t.Errorf("revision = %d", rev)
	}
	// Old cursor rejected after the revision change.
	if _, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4", Cursor: adj.NextCursor, Limit: 10}); adj.NextCursor != "" && !errors.Is(err, query.ErrRevisionChanged) {
		t.Errorf("stale cursor: %v", err)
	}

	adj, err = e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(adj.EventsUsed) != 1 || len(adj.Unadjustable) != 0 {
		t.Fatalf("adjusted: used=%d gaps=%+v", len(adj.EventsUsed), adj.Unadjustable)
	}
	before, after := adj.Items[0], adj.Items[len(adj.Items)-1]
	if before.Factor != "0.1000000000" || *before.AdjClose != "4.000000" || *before.AdjQuantity != before.Quantity*10 || before.Volume != before.Observation.Volume {
		t.Errorf("row before split: factor=%s close=%s qty=%d", before.Factor, *before.AdjClose, *before.AdjQuantity)
	}
	if after.Factor != "1.0000000000" || *after.AdjClose != "4.290000" {
		t.Errorf("row after split: %+v", after)
	}
	if adj.Items[29].Factor != "0.1000000000" || adj.Items[30].Factor != "1.0000000000" {
		t.Errorf("ex date boundary wrong: %s %s", adj.Items[29].Factor, adj.Items[30].Factor)
	}

	// Raw series untouched.
	raw, _ := e.qs.History(e.ctx, query.HistoryParams{InstrumentFilter: query.InstrumentFilter{CodNeg: "PETR4"}})
	if raw.Items[0].Close != 4000 || raw.Items[len(raw.Items)-1].Close != 429 {
		t.Errorf("raw series changed")
	}
}

func TestAdjustCashAndGaps(t *testing.T) {
	e := newEnv(t)
	// 2024-01-02 (Tue) .. 2024-01-12 (Fri), 9 weekdays, close 100.00.
	closes := make([]dec.Cents, 9)
	for i := range closes {
		closes[i] = 10000
	}
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), closes)

	// Dividend of R$ 2.00 with com date on Thursday 2024-01-04 -> ex 2024-01-05.
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeDividend, ComDate: civil.Of(2024, 1, 4), Value: "2", Reason: "manual test"}); err != nil {
		t.Fatal(err)
	}
	adj, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(adj.EventsUsed) != 1 || adj.EventsUsed[0].ExDate != civil.Of(2024, 1, 5) {
		t.Fatalf("used: %+v", adj.EventsUsed)
	}
	// f = (100 - 2) / 100 = 0.98 before ex; 1 from ex on. Quantity unchanged.
	if adj.Items[0].Factor != "0.9800000000" || *adj.Items[0].AdjClose != "98.000000" || *adj.Items[0].AdjQuantity != adj.Items[0].Quantity {
		t.Errorf("before ex: %+v", adj.Items[0])
	}
	if adj.Items[2].Factor != "0.9800000000" || adj.Items[3].Factor != "1.0000000000" {
		t.Errorf("boundary: %s %s", adj.Items[2].Factor, adj.Items[3].Factor)
	}
	// Stock-only mode ignores the dividend.
	st, _ := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4", Mode: events.ModeStock})
	if len(st.EventsUsed) != 0 || st.Items[0].Factor != "1.0000000000" {
		t.Errorf("stock mode applied cash: %+v", st.EventsUsed)
	}

	// A dividend whose com date has no observation (Saturday) cannot be applied.
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeJCP, ComDate: civil.Of(2024, 1, 6), Value: "1", Reason: "gap test"}); err != nil {
		t.Fatal(err)
	}
	adj, err = e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4"})
	if err != nil {
		t.Fatal(err)
	}
	if len(adj.Unadjustable) != 1 || !strings.Contains(adj.Unadjustable[0].Reason, "no observation") {
		t.Fatalf("gaps: %+v", adj.Unadjustable)
	}
	// Rows before the broken event are unadjustable; rows after still fine.
	if adj.Items[0].Adjustable || adj.Items[0].AdjClose != nil || !adj.Items[5].Adjustable {
		t.Errorf("adjustable flags: %v %v", adj.Items[0].Adjustable, adj.Items[5].Adjustable)
	}
	if _, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4", Strict: true}); !errors.Is(err, events.ErrUnadjustable) {
		t.Errorf("strict: %v", err)
	}
	// Window and pagination.
	pg, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4", From: civil.Of(2024, 1, 8), Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.Items) != 2 || pg.NextCursor == "" || pg.Items[0].TradeDate != civil.Of(2024, 1, 8) {
		t.Errorf("page: %+v", pg.Items)
	}
	pg2, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4", From: civil.Of(2024, 1, 8), Limit: 2, Cursor: pg.NextCursor})
	if err != nil || len(pg2.Items) != 2 || pg2.Items[0].TradeDate != civil.Of(2024, 1, 10) {
		t.Errorf("page 2: %v %+v", err, pg2)
	}
}

func TestManualReplaceCancelReject(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{10000, 10000, 10000, 10000})
	ev, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeBonus, ComDate: civil.Of(2024, 1, 3), FactorNum: 105, FactorDen: 100, Reason: "bonificação 5%"})
	if err != nil {
		t.Fatal(err)
	}
	if ev.ExDate != civil.Of(2024, 1, 4) || !ev.ExDateDerived {
		t.Errorf("ex date: %+v", ev)
	}
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: "BAD", Type: events.TypeBonus, ComDate: civil.Of(2024, 1, 3), FactorNum: 1, FactorDen: 1, Reason: "x"}); err == nil {
		t.Error("bad ISIN accepted")
	}
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeDividend, ComDate: civil.Of(2024, 1, 3), Value: "0", Reason: "x"}); err == nil {
		t.Error("zero value accepted")
	}
	rep, err := e.ev.Replace(e.ctx, ev.ID, events.NewEvent{ISIN: "BRPETRACNOR1", Type: events.TypeBonus, ComDate: civil.Of(2024, 1, 3), FactorNum: 110, FactorDen: 100, Reason: "era 10%, não 5%"})
	if err != nil {
		t.Fatal(err)
	}
	old, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1", Statuses: []string{events.StatusCancelled}})
	if len(old.Events) != 1 || *old.Events[0].SupersededBy != rep.ID || *rep.SupersedesID != ev.ID {
		t.Errorf("replace links: old=%+v new=%+v", old.Events, rep)
	}
	if err := e.ev.Cancel(e.ctx, rep.ID, "cancelado pela AGE"); err != nil {
		t.Fatal(err)
	}
	live, _ := e.ev.List(e.ctx, events.ListParams{ISIN: "BRPETRACNOR1"})
	if len(live.Events) != 0 {
		t.Errorf("live events after cancel: %+v", live.Events)
	}
	if err := e.ev.Reject(e.ctx, rep.ID, "x"); err == nil {
		t.Error("rejecting a non-proposal accepted")
	}
	var changes int
	e.db.QueryRow(`SELECT COUNT(*) FROM event_changes`).Scan(&changes)
	if changes < 4 {
		t.Errorf("audit trail rows = %d", changes)
	}
}
