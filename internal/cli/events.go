package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/phbpx/didi/internal/csvout"
	"github.com/phbpx/didi/internal/cvmsource"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
)

const eventsUsage = `didi events — corporate events (proventos, splits, bonuses)

Usage: didi events <subcommand> [flags]

  update [--years 2025,2026] [--no-fetch] [--limit N]   import CVM IPE indexes and Relatório de Proventos PDFs
  list [TICKER|ISIN] [--from D] [--to D] [--type T] [--all] list events (confirmed + proposed by default)
  pending                                                documents the parser could not read, and unavailable ones
  docs [--status S]                                      source documents
  detect [TICKER] [--threshold 0.25] [--tolerance 0.02]  propose stock events from price jumps
  confirm ID --reason R [--type T] [--factor N/D] [--ex-date D] [--com-date D]
  reject ID --reason R
  add --isin I --type T --com D (--value V | --factor N/D) [--ex D] [--approval D] [--payment D] --reason R
  replace ID <same flags as add>                         cancel ID and record a corrected event in its place
  cancel ID --reason R
  distinct ID_A ID_B --reason R [--withdraw]            record that two confirmed events are distinct distributions, not a refiling (reviewed pair)
  coverage                                               what the events base holds
  dedup [--dry-run]                                      cancel exact duplicates across filings and lines replaced by a refiling of the same act; list what is left for review
  import-csv FILE --reason R                             confirmed manual events from a CSV (FII rendimentos, gaps the sources lack)

Adjusted series: didi adjusted TICKER [--from D] [--to D] [--mode all|stock] [--strict] [--all]
`

func (a *app) cmdEvents(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.stderr, eventsUsage)
		return 2
	}
	sub, rest := args[0], args[1:]
	ev := events.New(a.db)
	switch sub {
	case "update":
		return a.eventsUpdate(ctx, ev, rest)
	case "list":
		return a.eventsList(ctx, ev, rest)
	case "pending":
		if a.printHelp(rest, "didi events pending") {
			return 0
		}
		return a.eventsDocs(ctx, ev, []string{"--pending"})
	case "docs":
		return a.eventsDocs(ctx, ev, rest)
	case "detect":
		return a.eventsDetect(ctx, ev, rest)
	case "confirm":
		return a.eventsConfirm(ctx, ev, rest)
	case "reject":
		return a.eventsReject(ctx, ev, rest)
	case "add":
		return a.eventsAdd(ctx, ev, rest, 0)
	case "replace":
		if a.printHelp(rest, "didi events replace ID <flags>") {
			return 0
		}
		if len(rest) == 0 {
			fmt.Fprintln(a.stderr, "usage: didi events replace ID <flags>")
			return 2
		}
		id, err := strconv.ParseInt(rest[0], 10, 64)
		if err != nil {
			return a.fail(fmt.Errorf("bad event id %q", rest[0]))
		}
		return a.eventsAdd(ctx, ev, rest[1:], id)
	case "cancel":
		return a.eventsCancel(ctx, ev, rest)
	case "distinct":
		return a.eventsDistinct(ctx, ev, rest)
	case "coverage":
		if a.printHelp(rest, "didi events coverage") {
			return 0
		}
		return a.eventsCoverage(ctx, ev)
	case "import-csv":
		fs := a.flags("events import-csv")
		reason := fs.String("reason", "", "where the numbers come from (required)")
		pos, ok := a.parse(fs, rest)
		if !ok || len(pos) != 1 {
			fmt.Fprintln(a.stderr, "usage: didi events import-csv FILE.csv --reason \"...\"\n  columns: isin|codneg, type, com_date, [ex_date], [payment_date], [approval_date], value|factor, [note]")
			return 2
		}
		res, err := ev.ImportCSV(ctx, pos[0], *reason)
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(res)
			return 0
		}
		fmt.Fprintf(a.stdout, "%s %s: %d line(s) · %d event(s) created · %d duplicate(s) · base revision %d\n", res.Status, res.FileName, res.Lines, res.Created, res.Duplicates, res.Revision)
		return 0
	case "dedup":
		fs := a.flags("events dedup")
		dry := fs.Bool("dry-run", false, "report what would be cancelled and what is left for review, without changing the base")
		if pos, ok := a.parse(fs, rest); !ok || len(pos) != 0 {
			fmt.Fprintln(a.stderr, "usage: didi events dedup [--dry-run]")
			return 2
		}
		run := ev.Dedup
		if *dry {
			run = ev.PreviewDedup
		}
		res, err := run(ctx)
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(res)
			return 0
		}
		if res.DryRun {
			fmt.Fprintln(a.stdout, "dry run: nothing was changed; the counts say what `didi events dedup` would do")
		}
		fmt.Fprintf(a.stdout, "%d duplicate group(s), %d exact duplicate(s) cancelled, %d event(s) replaced by a refiling of the same act, %d line(s) of one document restored, %d pair(s) already reviewed as distinct, base revision %d\n",
			res.Groups, res.Cancelled, res.Refiled, res.Restored, res.Reviewed, res.Revision)
		for _, p := range res.Suspects {
			fmt.Fprintf(a.stdout, "review %s com %s pay %s: #%d %s vs #%d %s — %s (settle with: didi events cancel ID --reason ... | didi events distinct ID_A ID_B --reason ...)\n",
				p.ISIN, p.ComDate, p.PaymentDate, p.EventA, p.ValueA, p.EventB, p.ValueB, p.Note)
		}
		return 0
	case "-h", "--help", "help":
		fmt.Fprint(a.stdout, eventsUsage)
		return 0
	default:
		fmt.Fprintf(a.stderr, "didi events: unknown subcommand %q\n\n%s", sub, eventsUsage)
		return 2
	}
}

// --- update ----------------------------------------------------------------

type eventsUpdateReport struct {
	Indexes   []*events.IndexResult `json:"indexes"`
	Documents *events.ProcessResult `json:"documents"`
	ExDates   int                   `json:"ex_dates_filled"`
}

// runEventsUpdate downloads the IPE indexes for the years, imports them,
// fetches and imports new documents. Shared by `events update` and
// `update --events`.
func (a *app) runEventsUpdate(ctx context.Context, ev *events.Service, years []int, fetch bool, limit int, retryPending bool) (*eventsUpdateReport, error) {
	rep := &eventsUpdateReport{}
	var client *cvmsource.Client
	if fetch {
		client = cvmsource.New(Version)
	}
	dir := filepath.Join(a.db.Dir, "incoming", "cvm")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for _, y := range years {
		path := filepath.Join(dir, cvmsource.IPEIndexName(y))
		if client != nil {
			fmt.Fprintf(a.stderr, "fetching %s\n", cvmsource.IPEIndexName(y))
			if _, err := client.FetchIPEIndex(ctx, y, dir); err != nil {
				return rep, err
			}
		} else if _, err := os.Stat(path); err != nil {
			fmt.Fprintf(a.stderr, "skipping %d: no index on disk and --no-fetch\n", y)
			continue
		}
		ir, err := ev.ImportIndex(ctx, path)
		if err != nil {
			return rep, err
		}
		rep.Indexes = append(rep.Indexes, ir)
	}
	opts := events.ProcessOptions{Limit: limit, Log: a.stderr, RetryPending: retryPending}
	if client != nil {
		opts.Fetcher = client
	}
	pr, err := ev.ProcessDocuments(ctx, opts)
	rep.Documents = pr
	if err != nil {
		return rep, err
	}
	rep.ExDates, err = ev.RefreshExDates(ctx)
	return rep, err
}

func (a *app) eventsUpdate(ctx context.Context, ev *events.Service, args []string) int {
	fs := a.flags("events update")
	yearsFlag := fs.String("years", "", "comma-separated years (default: current and previous)")
	noFetch := fs.Bool("no-fetch", false, "do not download; import only indexes and PDFs already on disk")
	limit := fs.Int("limit", 0, "max documents to process in this run (0 = all)")
	retryPending := fs.Bool("retry-pending", false, "re-parse documents left pending (after a parser fix)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	var years []int
	if *yearsFlag == "" {
		y := time.Now().Year()
		years = []int{y - 1, y}
	} else {
		for _, s := range splitCSV(*yearsFlag) {
			y, err := strconv.Atoi(s)
			if err != nil {
				return a.fail(fmt.Errorf("bad year %q", s))
			}
			years = append(years, y)
		}
	}
	rep, err := a.runEventsUpdate(ctx, ev, years, !*noFetch, *limit, *retryPending)
	if a.json && rep != nil {
		a.emit(rep)
	}
	if err != nil {
		return a.fail(err)
	}
	if !a.json {
		a.printEventsUpdate(rep)
	}
	return 0
}

func (a *app) printEventsUpdate(rep *eventsUpdateReport) {
	for _, ir := range rep.Indexes {
		fmt.Fprintf(a.stdout, "%-4s %s: %d rows, %d proventos documents, %d new, %d unchanged, %d superseded\n",
			ir.Status, ir.FileName, ir.Rows, ir.Proventos, ir.NewDocs, ir.Unchanged, ir.Superseded)
	}
	if d := rep.Documents; d != nil {
		fmt.Fprintf(a.stdout, "documents: considered %d · fetched %d · imported %d · pending %d · unavailable %d · skipped %d\n",
			d.Considered, d.Fetched, d.Imported, d.Pending, d.Unavailable, d.Skipped)
		fmt.Fprintf(a.stdout, "events: created %d · cancelled (reapresentação) %d · replaced by a refiling of the same act %d · repeated lines %d · orphan ISIN %d · ex dates filled %d · base revision %d\n",
			d.EventsCreated, d.EventsCancelled, d.EventsRefiled, d.EventsDuplicate, d.Orphans, rep.ExDates, d.Revision)
		if d.Pending > 0 {
			fmt.Fprintln(a.stdout, "see: didi events pending")
		}
	}
}

// --- list / docs / coverage --------------------------------------------------

func (a *app) eventsList(ctx context.Context, ev *events.Service, args []string) int {
	fs := a.flags("events list")
	from := fs.String("from", "", "com date >= (YYYY-MM-DD)")
	to := fs.String("to", "", "com date <= (YYYY-MM-DD)")
	typ := fs.String("type", "", "comma-separated types")
	status := fs.String("status", "", "comma-separated statuses")
	all := fs.Bool("all", false, "include rejected and cancelled")
	limit := fs.Int("limit", 200, "max rows")
	after := fs.Int64("after", 0, "events with id > this")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	p := events.ListParams{Types: splitCSV(*typ), Statuses: splitCSV(*status), Limit: *limit, AfterID: *after}
	if *all {
		p.Statuses = []string{events.StatusConfirmed, events.StatusProposed, events.StatusRejected, events.StatusCancelled}
	}
	if len(pos) > 0 {
		if len(pos[0]) == 12 && strings.HasPrefix(strings.ToUpper(pos[0]), "BR") {
			p.ISIN = pos[0]
		} else {
			p.CodNeg = pos[0]
		}
	}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	res, err := ev.List(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		return a.csvOut(csvout.Events(res.Events))
	}
	if len(res.Events) == 0 {
		fmt.Fprintf(a.stdout, "no events (isins: %v, revision %d)\n", res.ISINs, res.Revision)
		return 0
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tISIN\tTYPE\tSTATUS\tCOM\tEX\tPAYMENT\tVALUE\tFACTOR\tSOURCE\tDOC\tNOTE")
	for _, e := range res.Events {
		factor := ""
		if e.FactorNum != nil && e.FactorDen != nil {
			factor = fmt.Sprintf("%d/%d", *e.FactorNum, *e.FactorDen)
		}
		doc := ""
		if e.DocumentID != nil {
			doc = fmt.Sprint(*e.DocumentID)
		}
		ex := e.ExDate.String()
		if e.ExDate.IsZero() {
			ex = "-"
		} else if e.ExDateDerived {
			ex += "*"
		}
		pay := "-"
		if !e.PaymentDate.IsZero() {
			pay = e.PaymentDate.String()
		}
		note := truncate(e.Reason, 50)
		if e.Evidence != "" {
			note = e.Evidence + " · " + note
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			e.ID, e.ISIN, e.Type, e.Status, e.ComDate, ex, pay, e.ValueText, factor, e.Source, doc, note)
	}
	tw.Flush()
	fmt.Fprintf(a.stdout, "%d events · revision %d · ex* = derived from the base calendar\n", len(res.Events), res.Revision)
	if res.NextAfterID > 0 {
		fmt.Fprintf(a.stdout, "more: --after %d\n", res.NextAfterID)
	}
	return 0
}

func (a *app) eventsDocs(ctx context.Context, ev *events.Service, args []string) int {
	fs := a.flags("events docs")
	status := fs.String("status", "", "listed | imported | pending | superseded | unavailable")
	pending := fs.Bool("pending", false, "pending and unavailable only")
	limit := fs.Int("limit", 100, "max rows")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	var docs []events.Document
	if *pending {
		p, err := ev.Documents(ctx, events.DocPending, *limit)
		if err != nil {
			return a.fail(err)
		}
		u, err := ev.Documents(ctx, events.DocUnavailable, *limit)
		if err != nil {
			return a.fail(err)
		}
		docs = append(p, u...)
	} else {
		var err error
		if docs, err = ev.Documents(ctx, *status, *limit); err != nil {
			return a.fail(err)
		}
	}
	if a.json {
		a.emit(docs)
		return 0
	}
	if len(docs) == 0 {
		fmt.Fprintln(a.stdout, "no documents")
		return 0
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tPROTOCOL\tV\tSTATUS\tCOMPANY\tDELIVERED\tNOTE")
	for _, d := range docs {
		fmt.Fprintf(tw, "%d\t%s\t%d\t%s\t%s\t%s\t%s\n", d.ID, d.Protocol, d.Version, d.Status, truncate(d.Company, 30), d.DeliveryDate, truncate(d.Note, 80))
	}
	tw.Flush()
	return 0
}

func (a *app) eventsCoverage(ctx context.Context, ev *events.Service) int {
	c, err := ev.EventsCoverage(ctx)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(c)
		return 0
	}
	fmt.Fprintf(a.stdout, "revision %d · confirmed events %s → %s · open proposals %d · orphan ISIN %d · unsettled refiled acts %d · reviewed pairs %d\n", c.Revision, c.FirstComDate, c.LastComDate, c.OpenProposals, c.Orphans, c.UnsettledActs, c.ReviewedPairs)
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SOURCE\tTYPE\tSTATUS\tCOUNT")
	for _, r := range c.Events {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\n", r.Source, r.Type, r.Status, r.Count)
	}
	tw.Flush()
	fmt.Fprintln(a.stdout)
	tw = tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "DOCUMENTS\tSTATUS\tCOUNT")
	for _, r := range c.Documents {
		fmt.Fprintf(tw, "%s\t%s\t%d\n", r.Source, r.Status, r.Count)
	}
	tw.Flush()
	for _, g := range c.KnownGaps {
		fmt.Fprintln(a.stdout, "gap:", g)
	}
	return 0
}

// --- detector and manual operations -------------------------------------------

func (a *app) eventsDetect(ctx context.Context, ev *events.Service, args []string) int {
	fs := a.flags("events detect")
	threshold := fs.Float64("threshold", 0.25, "minimum relative jump close -> next open")
	tolerance := fs.Float64("tolerance", events.TypicalTolerance, "max relative distance to a typical ratio")
	minObs := fs.Int("min-obs", 20, "observations required before the jump")
	bdi := fs.String("bdi", "", "CODBDI filter")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	p := events.DetectParams{Threshold: *threshold, Tolerance: *tolerance, MinObs: *minObs, CodBDI: *bdi}
	if len(pos) > 0 {
		p.CodNeg = strings.ToUpper(pos[0])
	}
	res, err := ev.Pass(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if len(res.Proposals) > 0 {
		tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "EVENT\tTICKER\tISIN\tCOM\tEX\tCLOSE\tNEXT OPEN\tRATIO\tTYPE\tLABEL\tNEW")
		for _, p := range res.Proposals {
			isNew := "yes"
			if p.Existing {
				isNew = "no"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%.4f\t%s\t%s\t%s\n", p.EventID, p.CodNeg, p.ISIN, p.ComDate, p.ExDate, p.Close, p.NextOpen, p.Ratio, p.Type, p.Label, isNew)
		}
		tw.Flush()
	}
	fmt.Fprintf(a.stdout, "%d jump(s), %d new proposal(s), %d reclassified · base revision %d\n", res.Jumps, res.New, res.Reclassified, res.Revision)
	a.printOpenProposals(res)
	fmt.Fprintln(a.stdout, "nothing is applied until confirmed: didi events confirm ID --reason \"...\" [--factor N/D] · didi events reject ID --reason \"...\"")
	return 0
}

// eventsWrite reports whether an events subcommand changes events, so that
// the detector pass runs after it (the evidence of a proposal depends on the
// cash events and on the state of the other classes of the issuer). A dry
// run changes nothing; detect is the pass itself.
func eventsWrite(args []string) bool {
	if len(args) == 0 {
		return false
	}
	for _, a := range args[1:] {
		if a == "--dry-run" || a == "-dry-run" || a == "-h" || a == "--help" {
			return false
		}
	}
	switch args[0] {
	case "update", "confirm", "reject", "add", "replace", "cancel", "distinct", "dedup", "import-csv":
		return true
	}
	return false
}

// detectorPass runs the pass after a command that changed quotes or events
// and says what it did, when it did something. It never fails the command:
// the load already happened.
func (a *app) detectorPass(ctx context.Context) {
	res, err := events.New(a.db).Pass(ctx, events.DetectParams{})
	if err != nil {
		fmt.Fprintln(a.stderr, "didi: detector pass:", err)
		return
	}
	if a.json || (res.New == 0 && res.Reclassified == 0) {
		return
	}
	fmt.Fprintf(a.stdout, "detector: %d new proposal(s), %d reclassified · base revision %d\n", res.New, res.Reclassified, res.Revision)
	a.printOpenProposals(res)
}

// printOpenProposals summarises the open detector proposals by evidence.
func (a *app) printOpenProposals(res *events.PassResult) {
	total := 0
	var parts []string
	for _, k := range []string{events.EvidenceCorroborated, events.EvidenceCorroboratedBySibling, events.EvidenceTypicalRatio, events.EvidenceLevelHeld,
		events.EvidencePriceMove, events.EvidenceMarketWide, events.EvidenceCashExplained, "unclassified"} {
		if n := res.Open[k]; n > 0 {
			total += n
			parts = append(parts, fmt.Sprintf("%s %d", k, n))
		}
	}
	if total == 0 {
		return
	}
	fmt.Fprintf(a.stdout, "open proposals: %d (%s) · %d are price jumps with no confirmed event that held their level (didi events list TICKER, didi events detect)\n",
		total, strings.Join(parts, ", "), res.Unexplained)
}

func (a *app) eventsConfirm(ctx context.Context, ev *events.Service, args []string) int {
	fs := a.flags("events confirm")
	reason := fs.String("reason", "", "why (required)")
	typ := fs.String("type", "", "override type")
	factor := fs.String("factor", "", "N/D: new quantity = old * N / D")
	exDate := fs.String("ex-date", "", "override ex date")
	comDate := fs.String("com-date", "", "override com date")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi events confirm ID --reason R [--type T] [--factor N/D]")
		return 2
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil {
		return a.fail(fmt.Errorf("bad event id %q", pos[0]))
	}
	c := events.Change{Type: *typ, Reason: *reason}
	if c.FactorNum, c.FactorDen, err = parseFactor(*factor); err != nil {
		return a.fail(err)
	}
	if c.ExDate, err = optDate(*exDate); err != nil {
		return a.fail(err)
	}
	if c.ComDate, err = optDate(*comDate); err != nil {
		return a.fail(err)
	}
	e, err := ev.Confirm(ctx, id, c)
	if err != nil {
		return a.fail(err)
	}
	return a.emitEvent(e, "confirmed")
}

func (a *app) eventsReject(ctx context.Context, ev *events.Service, args []string) int {
	fs := a.flags("events reject")
	reason := fs.String("reason", "", "why (required)")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi events reject ID --reason R")
		return 2
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil {
		return a.fail(fmt.Errorf("bad event id %q", pos[0]))
	}
	if err := ev.Reject(ctx, id, *reason); err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.stdout, "event #%d rejected\n", id)
	return 0
}

func (a *app) eventsCancel(ctx context.Context, ev *events.Service, args []string) int {
	fs := a.flags("events cancel")
	reason := fs.String("reason", "", "why (required)")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi events cancel ID --reason R")
		return 2
	}
	id, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil {
		return a.fail(fmt.Errorf("bad event id %q", pos[0]))
	}
	if err := ev.Cancel(ctx, id, *reason); err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.stdout, "event #%d cancelled (base revision bumped)\n", id)
	return 0
}

// eventsAdd handles `add` (replaceID == 0) and `replace ID`.
func (a *app) eventsAdd(ctx context.Context, ev *events.Service, args []string, replaceID int64) int {
	fs := a.flags("events add")
	isin := fs.String("isin", "", "ISIN (BR...)")
	typ := fs.String("type", "", "dividendo | jcp | rendimento | provento_dinheiro | desdobramento | grupamento | bonificacao")
	com := fs.String("com", "", "last day with rights (YYYY-MM-DD)")
	ex := fs.String("ex", "", "ex date (default: next session in the base)")
	approval := fs.String("approval", "", "approval date")
	payment := fs.String("payment", "", "payment date")
	value := fs.String("value", "", "gross value per unit (cash events)")
	factor := fs.String("factor", "", "N/D: new quantity = old * N / D (stock events)")
	reason := fs.String("reason", "", "why (required)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	n := events.NewEvent{ISIN: strings.ToUpper(*isin), Type: *typ, Value: *value, Reason: *reason}
	var err error
	if n.FactorNum, n.FactorDen, err = parseFactor(*factor); err != nil {
		return a.fail(err)
	}
	for _, d := range []struct {
		dst *civil.Date
		src string
	}{{&n.ComDate, *com}, {&n.ExDate, *ex}, {&n.ApprovalDate, *approval}, {&n.PaymentDate, *payment}} {
		if *d.dst, err = optDate(d.src); err != nil {
			return a.fail(err)
		}
	}
	var e *events.Event
	if replaceID > 0 {
		e, err = ev.Replace(ctx, replaceID, n)
	} else {
		e, err = ev.Add(ctx, n)
	}
	if err != nil {
		return a.fail(err)
	}
	return a.emitEvent(e, "recorded")
}

func (a *app) emitEvent(e *events.Event, verb string) int {
	if a.json {
		a.emit(e)
		return 0
	}
	b, _ := json.MarshalIndent(e, "", "  ")
	fmt.Fprintf(a.stdout, "event #%d %s (status %s, revision %v)\n%s\n", e.ID, verb, e.Status, deref64(e.Revision), b)
	return 0
}

// --- adjusted series ----------------------------------------------------------

func (a *app) cmdAdjusted(ctx context.Context, args []string) int {
	fs := a.flags("adjusted")
	from := fs.String("from", "", "first date, inclusive")
	to := fs.String("to", "", "last date, inclusive")
	bdi := fs.String("bdi", "", "CODBDI filter")
	market := fs.String("market", "", "TPMERC filter")
	mode := fs.String("mode", events.ModeAll, "all | stock")
	strict := fs.Bool("strict", false, "fail if any stretch cannot be adjusted")
	limit := fs.Int("limit", 0, "rows per page")
	cursor := fs.String("cursor", "", "continue from cursor")
	all := fs.Bool("all", false, "follow cursors")
	fs.Bool("adjusted", true, "(accepted for `didi query --adjusted`)")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi adjusted TICKER [--from D] [--to D] [--mode all|stock] [--strict]")
		return 2
	}
	p := events.AdjustParams{CodNeg: strings.ToUpper(pos[0]), CodBDI: *bdi, TpMerc: *market, Mode: *mode, Strict: *strict, Limit: *limit, Cursor: *cursor}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	ev := events.New(a.db)
	qs := query.New(a.db)
	var pages []*events.AdjustedPage
	for {
		page, err := ev.Adjusted(ctx, qs, p)
		if err != nil {
			if errors.Is(err, events.ErrUnadjustable) && page != nil && !a.json {
				for _, g := range page.Unadjustable {
					fmt.Fprintf(a.stderr, "unadjustable %s → %s: %s (event #%d)\n", g.From, g.To, g.Reason, g.EventID)
				}
			}
			return a.fail(err)
		}
		pages = append(pages, page)
		if !*all || page.NextCursor == "" {
			break
		}
		p.Cursor = page.NextCursor
	}
	if a.json {
		if len(pages) == 1 {
			a.emit(pages[0])
		} else {
			merged := *pages[0]
			merged.Items, merged.NextCursor = nil, ""
			for _, pg := range pages {
				merged.Items = append(merged.Items, pg.Items...)
			}
			a.emit(merged)
		}
		return 0
	}
	if a.csv {
		var items []events.AdjustedRow
		for _, pg := range pages {
			items = append(items, pg.Items...)
		}
		return a.csvOut(csvout.Adjusted(items))
	}
	first := pages[0]
	if len(first.Instruments) == 0 {
		fmt.Fprintf(a.stdout, "no instrument %q in the base (revision %d)\n", p.CodNeg, first.Revision)
		return 0
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "DATE\tTICKER\tCLOSE\tFACTOR\tADJ CLOSE\tADJ OPEN\tADJ HIGH\tADJ LOW\tQTY\tADJ QTY")
	n := 0
	for _, pg := range pages {
		for _, r := range pg.Items {
			n++
			if !r.Adjustable {
				fmt.Fprintf(tw, "%s\t%s\t%s\t(n/a)\t-\t-\t-\t-\t%d\t-\n", r.TradeDate, r.CodNeg, r.Close, r.Quantity)
				continue
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\n", r.TradeDate, r.CodNeg, r.Close, r.Factor, *r.AdjClose, *r.AdjOpen, *r.AdjHigh, *r.AdjLow, r.Quantity, *r.AdjQuantity)
		}
	}
	tw.Flush()
	last := pages[len(pages)-1]
	fmt.Fprintf(a.stdout, "%d rows · mode %s · revision %d · %d event(s) applied", n, first.Mode, first.Revision, len(first.EventsUsed))
	if len(first.Unadjustable) > 0 {
		fmt.Fprintf(a.stdout, " · %d unadjustable stretch(es)", len(first.Unadjustable))
	}
	fmt.Fprintln(a.stdout)
	for _, e := range first.EventsUsed {
		fmt.Fprintf(a.stdout, "  event #%d %s %s ex %s value %s factor %s\n", e.ID, e.Type, e.ISIN, e.ExDate, e.ValueText, factorText(e))
	}
	for _, g := range first.Unadjustable {
		fmt.Fprintf(a.stdout, "  unadjustable %s → %s: %s (event #%d)\n", g.From, g.To, g.Reason, g.EventID)
	}
	if last.NextCursor != "" {
		fmt.Fprintf(a.stdout, "more: --cursor %s  (or --all)\n", last.NextCursor)
	}
	return 0
}

// --- helpers --------------------------------------------------------------------

func optDate(s string) (civil.Date, error) {
	if strings.TrimSpace(s) == "" {
		return civil.Date{}, nil
	}
	return civil.Parse(s)
}

func parseFactor(s string) (int64, int64, error) {
	if strings.TrimSpace(s) == "" {
		return 0, 0, nil
	}
	n, d, ok := strings.Cut(s, "/")
	if !ok {
		return 0, 0, fmt.Errorf("factor must be N/D, got %q", s)
	}
	num, err1 := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
	den, err2 := strconv.ParseInt(strings.TrimSpace(d), 10, 64)
	if err1 != nil || err2 != nil || num <= 0 || den <= 0 {
		return 0, 0, fmt.Errorf("factor must be positive integers N/D, got %q", s)
	}
	return num, den, nil
}

func factorText(e events.Event) string {
	if e.FactorNum == nil || e.FactorDen == nil {
		return "-"
	}
	return fmt.Sprintf("%d/%d", *e.FactorNum, *e.FactorDen)
}

func deref64(p *int64) any {
	if p == nil {
		return "-"
	}
	return *p
}

// eventsDistinct records (or withdraws) the review of a pair the refiling
// rule does not decide: both events are real, distinct distributions.
func (a *app) eventsDistinct(ctx context.Context, ev *events.Service, args []string) int {
	fs := a.flags("events distinct")
	reason := fs.String("reason", "", "what the documents show (required)")
	withdraw := fs.Bool("withdraw", false, "undo a previous 'distinct' for this pair")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 2 {
		fmt.Fprintln(a.stderr, "usage: didi events distinct ID_A ID_B --reason R [--withdraw]")
		return 2
	}
	var ids [2]int64
	for i, p := range pos {
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return a.fail(fmt.Errorf("bad event id %q", p))
		}
		ids[i] = id
	}
	if *withdraw {
		if err := ev.WithdrawDistinct(ctx, ids[0], ids[1], *reason); err != nil {
			return a.fail(err)
		}
		fmt.Fprintf(a.stdout, "review withdrawn: #%d and #%d go back to the rules (base revision bumped)\n", ids[0], ids[1])
		return 0
	}
	if err := ev.MarkDistinct(ctx, ids[0], ids[1], *reason); err != nil {
		return a.fail(err)
	}
	fmt.Fprintf(a.stdout, "events #%d and #%d recorded as distinct distributions; both stay confirmed (base revision bumped)\n", ids[0], ids[1])
	return 0
}
