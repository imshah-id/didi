package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"text/tabwriter"

	"github.com/phbpx/didi/internal/csvout"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
)

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
func sortStrings(s []string)              { sort.Strings(s) }

func (a *app) cmdSearch(ctx context.Context, args []string) int {
	fs := a.flags("search")
	market := fs.String("market", "", "TPMERC filter, e.g. 010")
	bdi := fs.String("bdi", "", "CODBDI filter, e.g. 02")
	limit := fs.Int("limit", 50, "rows per page")
	cursor := fs.String("cursor", "", "continue from this cursor")
	groupBy := fs.String("group-by", "", "aggregate instead of listing: codbdi | especi | codbdi,especi")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	text := ""
	if len(pos) > 0 {
		text = pos[0]
	}
	res, err := query.New(a.db).SearchInstruments(ctx, query.SearchParams{
		Text: text, TpMerc: *market, CodBDI: *bdi, Limit: *limit, Cursor: *cursor, GroupBy: *groupBy})
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	if *groupBy != "" {
		fmt.Fprintln(tw, "BDI\tSPEC\tINSTRUMENTS\tFIRST\tLAST")
		for _, g := range res.Groups {
			fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\n", g.CodBDI, g.Especi, g.Instruments, g.FirstDate, g.LastDate)
		}
		tw.Flush()
		fmt.Fprintf(a.stdout, "%d instruments match · revision %d\n", res.Total, res.Revision)
		return 0
	}
	fmt.Fprintln(tw, "TICKER\tMKT\tBDI\tNAME\tSPEC\tISIN\tFIRST\tLAST\tROWS")
	for _, in := range res.Instruments {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\n",
			in.CodNeg, in.TpMerc, in.CodBDI, in.NomRes, in.Especi, in.CodIsi, in.FirstDate, in.LastDate, in.Observations)
	}
	tw.Flush()
	fmt.Fprintf(a.stdout, "%d of %d matching · revision %d\n", len(res.Instruments), res.Total, res.Revision)
	if res.NextCursor != "" {
		fmt.Fprintf(a.stdout, "more: --cursor %s\n", res.NextCursor)
	}
	return 0
}

func (a *app) cmdQuery(ctx context.Context, args []string) int {
	fs := a.flags("query")
	from := fs.String("from", "", "first date, inclusive (YYYY-MM-DD)")
	to := fs.String("to", "", "last date, inclusive (YYYY-MM-DD)")
	market := fs.String("market", "", "TPMERC filter")
	bdi := fs.String("bdi", "", "CODBDI filter")
	limit := fs.Int("limit", 0, "rows per page (default 500)")
	cursor := fs.String("cursor", "", "continue from this cursor")
	all := fs.Bool("all", false, "follow cursors until the series is exhausted")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi query <ticker> [--from D] [--to D]")
		return 2
	}
	p := query.HistoryParams{
		InstrumentFilter: query.InstrumentFilter{CodNeg: pos[0], TpMerc: *market, CodBDI: *bdi},
		Limit:            *limit, Cursor: *cursor,
	}
	var err error
	if *from != "" {
		if p.From, err = civil.Parse(*from); err != nil {
			return a.fail(err)
		}
	}
	if *to != "" {
		if p.To, err = civil.Parse(*to); err != nil {
			return a.fail(err)
		}
	}
	svc := query.New(a.db)
	var pages []*query.HistoryPage
	for {
		page, err := svc.History(ctx, p)
		if err != nil {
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
			merged.Items = nil
			merged.NextCursor = ""
			for _, pg := range pages {
				merged.Items = append(merged.Items, pg.Items...)
			}
			a.emit(merged)
		}
		return 0
	}
	if a.csv {
		var items []query.Observation
		for _, pg := range pages {
			items = append(items, pg.Items...)
		}
		return a.csvOut(csvout.History(items))
	}
	first := pages[0]
	if len(first.Instruments) == 0 {
		fmt.Fprintf(a.stdout, "no instrument %q in the base (revision %d)\n", p.CodNeg, first.Revision)
		return 0
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "DATE\tTICKER\tBDI\tCUR\tFACTOR\tOPEN\tHIGH\tLOW\tCLOSE\tTRADES\tQTY\tVOLUME")
	n := 0
	for _, pg := range pages {
		for _, o := range pg.Items {
			n++
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%d\t%d\t%s\n",
				o.TradeDate, o.CodNeg, o.CodBDI, o.ModRef, o.FatCot, o.Open, o.High, o.Low, o.Close, o.Trades, o.Quantity, o.Volume)
		}
	}
	tw.Flush()
	last := pages[len(pages)-1]
	if n == 0 {
		fmt.Fprintf(a.stdout, "instrument known, no observations in range (revision %d)\n", first.Revision)
	} else {
		fmt.Fprintf(a.stdout, "%d rows · revision %d · prices are nominal/unadjusted\n", n, first.Revision)
	}
	if last.NextCursor != "" {
		fmt.Fprintf(a.stdout, "more: --cursor %s  (or --all)\n", last.NextCursor)
	}
	return 0
}

func (a *app) cmdLatest(ctx context.Context, args []string) int {
	fs := a.flags("latest")
	market := fs.String("market", "", "TPMERC filter")
	bdi := fs.String("bdi", "", "CODBDI filter")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	if len(pos) == 0 {
		fmt.Fprintln(a.stderr, "usage: didi latest <ticker>...")
		return 2
	}
	res, err := query.New(a.db).Latest(ctx, pos, query.InstrumentFilter{TpMerc: *market, CodBDI: *bdi})
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		return a.csvOut(csvout.Latest(res.Quotes))
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "TICKER\tBDI\tLAST DATE\tCLOSE\tCUR\tFACTOR\tVOLUME\tNAME")
	for _, q := range res.Quotes {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n",
			q.Instrument.CodNeg, q.Instrument.CodBDI, q.Latest.TradeDate, q.Latest.Close, q.Latest.ModRef, q.Latest.FatCot, q.Latest.Volume, q.Latest.NomRes)
	}
	tw.Flush()
	for _, nf := range res.NotFound {
		fmt.Fprintf(a.stdout, "%s: not in the base\n", nf)
	}
	fmt.Fprintf(a.stdout, "revision %d · \"last\" means last imported, not last traded\n", res.Revision)
	return 0
}

func (a *app) cmdCoverage(ctx context.Context, args []string) int {
	fs := a.flags("coverage")
	market := fs.String("market", "", "TPMERC filter")
	bdi := fs.String("bdi", "", "CODBDI filter")
	by := fs.String("by", "year", "bucket granularity: year | month")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	p := query.CoverageParams{InstrumentFilter: query.InstrumentFilter{TpMerc: *market, CodBDI: *bdi}, Granularity: query.Granularity(*by)}
	if len(pos) > 0 {
		p.CodNeg = pos[0]
	}
	res, err := query.New(a.db).Coverage(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if res.Observations == 0 {
		fmt.Fprintf(a.stdout, "no observations match (revision %d)\n", res.Revision)
		return 0
	}
	fmt.Fprintf(a.stdout, "%d instruments · %d observations · %s → %s · revision %d\n",
		res.Instruments, res.Observations, res.FirstDate, res.LastDate, res.Revision)
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PERIOD\tROWS")
	for _, b := range res.Buckets {
		fmt.Fprintf(tw, "%s\t%d\n", b.Period, b.Count)
	}
	tw.Flush()
	for _, ic := range res.PerInstrument {
		fmt.Fprintf(a.stdout, "\n%s/%s/%s %s — %s → %s, %d rows\n", ic.Instrument.CodNeg, ic.Instrument.TpMerc, ic.Instrument.CodBDI,
			ic.Instrument.NomRes, ic.Instrument.FirstDate, ic.Instrument.LastDate, ic.Instrument.Observations)
		tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
		for _, b := range ic.Buckets {
			fmt.Fprintf(tw, "  %s\t%d\n", b.Period, b.Count)
		}
		tw.Flush()
	}
	fmt.Fprintln(a.stdout, "\n"+res.Note)
	return 0
}
