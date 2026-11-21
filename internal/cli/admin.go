package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/query"
)

func (a *app) cmdImport(ctx context.Context, args []string) int {
	fs := a.flags("import")
	noKeep := fs.Bool("no-keep", false, "do not copy the source file into the data directory")
	noDetect := fs.Bool("no-detect", false, "do not run the price-jump detector after the load")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	if len(pos) == 0 {
		fmt.Fprintln(a.stderr, "usage: didi import <file>...")
		return 2
	}
	im := ingest.New(a.db)
	if *noKeep {
		im.KeepOriginal = false
	}
	var results []*ingest.Result
	failed := 0
	for _, path := range pos {
		r, err := im.ImportFile(ctx, path)
		if err != nil && r == nil {
			return a.fail(err)
		}
		results = append(results, r)
		if err != nil {
			failed++
		}
		if !a.json {
			a.printImportResult(r)
		}
		if ctx.Err() != nil {
			break
		}
	}
	if a.json {
		a.emit(results)
	}
	// One pass for the whole command, however many files it took.
	if !*noDetect {
		a.detectorPass(ctx)
	}
	if failed > 0 {
		return 1
	}
	return 0
}

func (a *app) printImportResult(r *ingest.Result) {
	fmt.Fprintf(a.stdout, "%s %s", statusGlyph(r), r.FileName)
	if r.ArchiveName != "" {
		fmt.Fprintf(a.stdout, " (%s, generated %s)", r.ArchiveName, r.GeneratedOn)
	}
	fmt.Fprintf(a.stdout, " #%d in %s\n", r.ImportID, r.Elapsed.Round(1e6))
	switch r.Status {
	case ingest.StatusCompleted:
		fmt.Fprintf(a.stdout, "     records %d · accepted %d · duplicated %d · conflicted %d · out of scope %d · revision %d\n",
			r.RecordsTotal, r.Accepted, r.Duplicated, r.Conflicted, r.OutOfScope, r.Revision)
		if r.Conflicted > 0 {
			fmt.Fprintf(a.stdout, "     %d conflict(s) recorded; existing data kept. See: didi conflicts --import %d\n", r.Conflicted, r.ImportID)
		}
	default:
		fmt.Fprintf(a.stdout, "     %s\n", r.Note)
	}
}

func (a *app) cmdImports(ctx context.Context, args []string) int {
	fs := a.flags("imports")
	status := fs.String("status", "", "completed | failed | noop")
	limit := fs.Int("limit", 50, "max rows")
	before := fs.Int64("before", 0, "only ids lower than this")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	res, err := query.New(a.db).ListImports(ctx, query.ImportsParams{Status: *status, Limit: *limit, BeforeID: *before})
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSTATUS\tFILE\tGENERATED\tREV\tRECORDS\tACCEPTED\tDUP\tCONFLICT\tOPEN\tOUT\tSTARTED\tNOTE")
	for _, im := range res.Imports {
		gen := ""
		if !im.GeneratedOn.IsZero() {
			gen = im.GeneratedOn.String()
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%s\t%s\n",
			im.ID, im.Status, im.FileName, gen, im.Revision, im.RecordsTotal, im.Accepted, im.Duplicated,
			im.Conflicted, im.OpenConflicts, im.OutOfScope, im.StartedAt, truncate(im.Note, 60))
	}
	tw.Flush()
	fmt.Fprintf(a.stdout, "base revision %d\n", res.Revision)
	if res.NextBeforeID > 0 {
		fmt.Fprintf(a.stdout, "more: didi imports --before %d\n", res.NextBeforeID)
	}
	return 0
}

func (a *app) cmdConflicts(ctx context.Context, args []string) int {
	fs := a.flags("conflicts")
	importID := fs.Int64("import", 0, "only conflicts raised by this import")
	all := fs.Bool("all", false, "include resolved conflicts")
	limit := fs.Int("limit", 100, "max rows")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	cs, err := query.New(a.db).ListConflicts(ctx, query.ConflictsParams{ImportID: *importID, IncludeResolved: *all, Limit: *limit})
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(cs)
		return 0
	}
	if len(cs) == 0 {
		fmt.Fprintln(a.stdout, "no conflicts")
		return 0
	}
	for _, c := range cs {
		state := "OPEN"
		if c.ResolvedAt != "" {
			state = c.Resolution + " (" + c.Reason + ")"
		}
		fmt.Fprintf(a.stdout, "#%d %s/%s/%s %s — existing import #%d line %d vs incoming import #%d line %d — %s\n",
			c.ID, c.CodNeg, c.TpMerc, c.CodBDI, c.TradeDate, c.ExistingImportID, c.ExistingLine, c.ImportID, c.Line, state)
		fmt.Fprintf(a.stdout, "   existing: %s\n   incoming: %s\n", diffOnly(c.Existing, c.Incoming, true), diffOnly(c.Existing, c.Incoming, false))
	}
	return 0
}

func (a *app) cmdResolve(ctx context.Context, args []string) int {
	fs := a.flags("resolve")
	importID := fs.Int64("import", 0, "resolve every open conflict raised by this import")
	ids := fs.String("conflict", "", "comma-separated conflict ids")
	accept := fs.Bool("accept-incoming", false, "replace stored observations with the incoming values")
	keep := fs.Bool("keep-existing", false, "keep stored observations and close the conflicts")
	reason := fs.String("reason", "", "why (required; recorded in the audit trail)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	if *accept == *keep {
		fmt.Fprintln(a.stderr, "didi resolve: choose exactly one of --accept-incoming or --keep-existing")
		return 2
	}
	p := ingest.ResolveParams{ImportID: *importID, Reason: *reason, Decision: ingest.KeepExisting}
	if *accept {
		p.Decision = ingest.AcceptIncoming
	}
	for _, s := range splitCSV(*ids) {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return a.fail(fmt.Errorf("bad conflict id %q", s))
		}
		p.ConflictIDs = append(p.ConflictIDs, id)
	}
	res, err := ingest.New(a.db).Resolve(ctx, p)
	if err != nil {
		if errors.Is(err, ingest.ErrStaleConflict) {
			fmt.Fprintln(a.stderr, "hint: list the conflict again with 'didi conflicts' and re-check before deciding")
		}
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	fmt.Fprintf(a.stdout, "resolved %d conflict(s), replaced %d observation(s); base revision %d\n", res.Resolved, res.Replaced, res.Revision)
	return 0
}

// diffOnly renders the fields of one side that differ from the other.
func diffOnly(existing, incoming []byte, showExisting bool) string {
	ex := map[string]any{}
	in := map[string]any{}
	if jsonUnmarshal(existing, &ex) != nil || jsonUnmarshal(incoming, &in) != nil {
		if showExisting {
			return string(existing)
		}
		return string(incoming)
	}
	var parts []string
	for k, ev := range ex {
		iv := in[k]
		if fmt.Sprint(ev) == fmt.Sprint(iv) {
			continue
		}
		v := iv
		if showExisting {
			v = ev
		}
		parts = append(parts, fmt.Sprintf("%s=%v", k, v))
	}
	sortStrings(parts)
	if len(parts) == 0 {
		return "(identical)"
	}
	return strings.Join(parts, " ")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}
