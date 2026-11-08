package events_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

func writeCSV(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImportCSVManualDistributions(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{10000, 10000, 10000, 10000, 10000})

	// BR dialect with BOM, ticker instead of ISIN, dd/mm/yyyy dates, comma decimals.
	br := "\ufeffcodneg;type;com_date;payment_date;value;note\r\n" +
		"PETR4;rendimento;31/01/2024;15/02/2024;1,10;informe de rendimentos jan/24\r\n" +
		"PETR4;rendimento;29/02/2024;15/03/2024;1,10;\r\n"
	p := writeCSV(t, e.dir, "rend.csv", br)
	if _, err := e.ev.ImportCSV(e.ctx, p, ""); err == nil {
		t.Fatal("import without reason accepted")
	}
	r, err := e.ev.ImportCSV(e.ctx, p, "Fundos.NET, consulta manual")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "completed" || r.Lines != 2 || r.Created != 2 || r.Duplicates != 0 || r.Revision != 2 {
		t.Fatalf("import: %+v", *r)
	}
	lr, _ := e.ev.List(e.ctx, events.ListParams{CodNeg: "PETR4"})
	if len(lr.Events) != 2 || lr.Events[0].Type != events.TypeIncome || lr.Events[0].Source != events.SourceManual ||
		lr.Events[0].ValueText != "1.10000000000" || lr.Events[0].ComDate != civil.Of(2024, 1, 31) || lr.Events[0].PaymentDate != civil.Of(2024, 2, 15) {
		t.Errorf("events: %+v", lr.Events)
	}
	if !strings.Contains(lr.Events[0].Reason, "informe de rendimentos jan/24") || !strings.Contains(string(lr.Events[0].Detail), `"line":2`) {
		t.Errorf("provenance: reason=%q detail=%s", lr.Events[0].Reason, lr.Events[0].Detail)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.dir, "originals", "manual")); len(entries) != 1 {
		t.Errorf("original preserved: %d", len(entries))
	}

	// Same file again: noop. Overlapping file in EN dialect with ISIN: duplicates skipped, new line created.
	if r2, _ := e.ev.ImportCSV(e.ctx, p, "again"); r2.Status != "noop" {
		t.Errorf("noop: %+v", *r2)
	}
	en := "isin,type,com_date,value\nBRPETRACNOR1,rendimento,2024-02-29,1.10\nBRPETRACNOR1,rendimento,2024-03-28,1.15\n"
	r3, err := e.ev.ImportCSV(e.ctx, writeCSV(t, e.dir, "rend2.csv", en), "update")
	if err != nil {
		t.Fatal(err)
	}
	if r3.Created != 1 || r3.Duplicates != 1 || r3.Revision != 3 {
		t.Errorf("overlap: %+v", *r3)
	}

	// Stock event via factor; adjustment picks it up.
	st := "codneg,type,com_date,factor\nPETR4,desdobramento,2024-01-03,2/1\n"
	if r4, err := e.ev.ImportCSV(e.ctx, writeCSV(t, e.dir, "split.csv", st), "AGE"); err != nil || r4.Created != 1 {
		t.Fatalf("stock: %+v %v", r4, err)
	}
	adj, err := e.ev.Adjusted(e.ctx, e.qs, events.AdjustParams{CodNeg: "PETR4", Mode: events.ModeStock})
	if err != nil || adj.Items[0].Factor != "0.5000000000" {
		t.Errorf("adjusted after csv split: %v %+v", err, adj.Items[0])
	}
}

func TestImportCSVRejectsWholeFile(t *testing.T) {
	e := newEnv(t)
	e.seedQuotes("q.txt", civil.Of(2024, 1, 2), []dec.Cents{10000, 10000})
	cases := map[string]string{
		"bad value":      "codneg,type,com_date,value\nPETR4,rendimento,2024-01-02,0.5\nPETR4,rendimento,2024-01-03,abc\n",
		"unknown ticker": "codneg,type,com_date,value\nNOPE3,rendimento,2024-01-02,0.5\n",
		"unknown column": "codneg,type,com_date,value,price\nPETR4,rendimento,2024-01-02,0.5,1\n",
		"missing com":    "codneg,type,value\nPETR4,rendimento,0.5\n",
		"bad type":       "codneg,type,com_date,value\nPETR4,bonus,2024-01-02,0.5\n",
		"empty":          "codneg,type,com_date,value\n",
	}
	for name, content := range cases {
		if _, err := e.ev.ImportCSV(e.ctx, writeCSV(t, e.dir, name+".csv", content), "t"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	lr, _ := e.ev.List(e.ctx, events.ListParams{CodNeg: "PETR4"})
	if len(lr.Events) != 0 {
		t.Errorf("events created by rejected files: %d", len(lr.Events))
	}
	var failed int
	e.db.QueryRow(`SELECT COUNT(*) FROM imports WHERE kind = 'manual_csv'`).Scan(&failed)
	if failed != 0 {
		t.Errorf("rejected files should leave no import rows (whole-file validation before the tx), got %d", failed)
	}
}
