package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/phbpx/didi/internal/csvout"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/screen"
	"github.com/phbpx/didi/internal/signals"
	"github.com/phbpx/didi/internal/types/civil"
)

// multiFlag collects a flag given more than once.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, " ") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

const screenUsage = `usage: didi screen [--where 'SIGNAL OP NUMBER']... [--order SIGNAL:asc|desc] [--limit N] [--cursor C]
                   [--bdi 02] [--tickers A,B,C] [--max-stale-days 5]

Lists the instruments whose signals satisfy YOUR criteria (PRD-F12, ADR-0001 rule 2-A).
Each --where compares one signal with one number (>= <= > < =); several are joined by AND.
Without --order the result is alphabetical by ticker. There are no built-in criteria.
Signals: ` + "%s" + `
`

func (a *app) cmdScreen(ctx context.Context, args []string) int {
	fs := a.flags("screen")
	var where multiFlag
	fs.Var(&where, "where", "criterion 'SIGNAL OP NUMBER' with OP one of >= <= > < = (repeatable; joined by AND)")
	order := fs.String("order", "", "order by one signal with explicit direction: SIGNAL:asc or SIGNAL:desc (default: alphabetical by ticker)")
	limit := fs.Int("limit", screen.DefaultLimit, fmt.Sprintf("rows per page (max %d)", screen.MaxLimit))
	cursor := fs.String("cursor", "", "continue from a previous page")
	bdi := fs.String("bdi", "", "CODBDI of the universe (default 02, round lot; any when --tickers is given)")
	market := fs.String("market", "", "TPMERC of the universe (default 010, cash market)")
	tickers := fs.String("tickers", "", "restrict the universe to these comma-separated tickers")
	stale := fs.Int("max-stale-days", screen.DefaultMaxStaleDays, "drop instruments whose last observation is more than N weekdays before the last trading day of the base")
	fs.Usage = func() {
		fmt.Fprintf(a.stderr, screenUsage, strings.Join(signals.Scalar, ", "))
		fs.PrintDefaults()
	}
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 0 {
		if ok {
			fs.Usage()
		}
		return 2
	}
	p := screen.Params{Limit: *limit, Cursor: *cursor, CodBDI: *bdi, TpMerc: *market, MaxStaleDays: stale, Today: civil.Today()}
	for _, w := range where {
		c, err := screen.ParseCriterion(w)
		if err != nil {
			return a.fail(err)
		}
		p.Criteria = append(p.Criteria, c)
	}
	o, err := screen.ParseOrder(*order)
	if err != nil {
		return a.fail(err)
	}
	p.Order = o
	if *tickers != "" {
		p.Tickers = strings.Split(*tickers, ",")
	}

	qs, ev := query.New(a.db), events.New(a.db)
	res, err := screen.New(qs, signals.New(qs, ev)).Compute(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		return a.csvOut(csvout.Screen(res))
	}

	u := res.Universe
	scope := "bdi " + u.CodBDI
	if u.CodBDI == "" {
		scope = "any bdi"
	}
	if len(u.Tickers) > 0 {
		scope += ", tickers " + strings.Join(u.Tickers, ",")
	}
	fmt.Fprintf(a.stdout, "universe: market %s, %s, last observation within %d weekdays of %s — %d instruments (%d stale left out) · today %s · revision %d\n",
		u.TpMerc, scope, u.MaxStaleDays, u.ReferenceDate, u.Size, u.ExcludedStale, res.Today, res.Revision)
	if len(u.UnknownTickers) > 0 {
		fmt.Fprintf(a.stdout, "unknown tickers: %s\n", strings.Join(u.UnknownTickers, ", "))
	}
	crit := make([]string, len(res.Criteria))
	for i, c := range res.Criteria {
		crit[i] = c.String()
	}
	if len(crit) == 0 {
		crit = []string{"(none)"}
	}
	by := "ticker (alphabetical)"
	if res.OrderedBy != nil {
		by = res.OrderedBy.Signal + " " + res.OrderedBy.Direction
	}
	fmt.Fprintf(a.stdout, "criteria: %s · ordered by: %s · matched %d\n", strings.Join(crit, " AND "), by, res.Matched)

	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintf(tw, "TICKER\tBDI\tNAME\tAS OF\t%s\n", strings.Join(res.Columns, "\t"))
	for _, r := range res.Rows {
		cells := make([]string, len(res.Columns))
		for i, c := range res.Columns {
			cells[i] = "—"
			if v, ok := r.Signals[c]; ok {
				cells[i] = formatCell(v)
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.CodNeg, r.CodBDI, r.Name, r.AsOf, strings.Join(cells, "\t"))
	}
	tw.Flush()
	if len(res.NotEvaluated) > 0 {
		fmt.Fprintln(a.stdout, "not evaluated (neither satisfy nor fail the criteria):")
		for _, ne := range res.NotEvaluated {
			fmt.Fprintf(a.stdout, "  %d — %s (e.g. %s)\n", ne.Count, ne.Reason, ne.Example)
		}
	}
	if res.NextCursor != "" {
		fmt.Fprintf(a.stdout, "more: --cursor %s\n", res.NextCursor)
	}
	fmt.Fprintln(a.stdout, "your criteria over dated facts; not a selection and not a recommendation (ADR-0001)")
	return 0
}

// formatCell renders one value of a screen row; money has two decimals so
// that volumes stay readable in a column.
func formatCell(v screen.Value) string {
	switch v.Unit {
	case "ratio", "ratio_annualized":
		return fmt.Sprintf("%+.2f%%", v.Value*100)
	case "brl":
		return fmt.Sprintf("%.2f", v.Value)
	case "boolean":
		if v.Value == 1 {
			return "yes"
		}
		return "no"
	default:
		return fmt.Sprintf("%.0f", v.Value)
	}
}
