package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/phbpx/didi/internal/bcbsource"
	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
)

func (a *app) benchmarks() *benchmarks.Service {
	return benchmarks.New(a.db, query.New(a.db), events.New(a.db))
}

// ratesCodes maps series names to Banco Central SGS codes.
var ratesCodes = map[string]int{benchmarks.SeriesCDI: bcbsource.CodeCDI, benchmarks.SeriesSelic: bcbsource.CodeSelic, benchmarks.SeriesIPCA: bcbsource.CodeIPCA}

// runRatesUpdate fetches each series from the day after its last stored
// point (minus a week of overlap, harmless thanks to idempotence) to today.
func (a *app) runRatesUpdate(ctx context.Context, series []string) ([]*benchmarks.ImportResult, error) {
	bm := a.benchmarks()
	client := bcbsource.New(Version)
	today := civil.Today()
	var out []*benchmarks.ImportResult
	for _, s := range series {
		s = strings.ToUpper(s)
		code, ok := ratesCodes[s]
		if !ok {
			return out, fmt.Errorf("unknown rate series %q (CDI, SELIC, IPCA)", s)
		}
		from := civil.Of(2021, 1, 1)
		if last, err := bm.LastDate(ctx, s); err != nil {
			return out, err
		} else if !last.IsZero() {
			from = last.AddDays(-7)
		}
		fmt.Fprintf(a.stderr, "fetching %s (SGS %d) %s → %s\n", s, code, from, today)
		pts, raw, err := client.Fetch(ctx, code, from, today)
		if err != nil {
			return out, err
		}
		rp := make([]benchmarks.RatePoint, len(pts))
		for i, p := range pts {
			rp[i] = benchmarks.RatePoint{Date: p.Date, Value: p.Value}
		}
		r, err := bm.ImportRates(ctx, s, rp, raw, fmt.Sprintf("bcb_sgs_%d_%s_%s.json", code, from.Compact(), today.Compact()))
		if err != nil {
			return out, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (a *app) cmdRates(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(a.stderr, "usage: didi rates update [--series CDI,SELIC,IPCA] | didi rates coverage")
		return 2
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(a.stdout, "usage: didi rates update [--series CDI,SELIC,IPCA] | didi rates coverage\n\n  update     fetch reference series from the Banco Central (default: CDI,IPCA; SELIC on request)\n  coverage   what the reference series hold")
		return 0
	}
	switch args[0] {
	case "update":
		fs := a.flags("rates update")
		series := fs.String("series", "CDI,IPCA", "comma-separated: CDI, SELIC, IPCA")
		if _, ok := a.parse(fs, args[1:]); !ok {
			return 2
		}
		res, err := a.runRatesUpdate(ctx, splitCSV(*series))
		if a.json && res != nil {
			a.emit(res)
		}
		if err != nil {
			return a.fail(err)
		}
		if !a.json {
			a.printRates(res)
		}
		return 0
	case "coverage":
		if a.printHelp(args[1:], "didi rates coverage") {
			return 0
		}
		cov, err := a.benchmarks().Coverage(ctx)
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(cov)
			return 0
		}
		if len(cov) == 0 {
			fmt.Fprintln(a.stdout, "no reference series; run: didi rates update")
			return 0
		}
		for _, c := range cov {
			fmt.Fprintf(a.stdout, "%-6s %s → %s · %d points\n", c.Series, c.First, c.Last, c.Points)
		}
		return 0
	default:
		fmt.Fprintf(a.stderr, "didi rates: unknown subcommand %q\n", args[0])
		return 2
	}
}

func (a *app) printRates(res []*benchmarks.ImportResult) {
	for _, r := range res {
		fmt.Fprintf(a.stdout, "%-9s %s: %d points · %d added · %d unchanged · %d conflicts · %s → %s · revision %d\n",
			r.Status, r.Series, r.Points, r.Added, r.Unchanged, r.Conflicts, r.First, r.Last, r.Revision)
	}
}

func (a *app) cmdCompare(ctx context.Context, args []string) int {
	fs := a.flags("compare")
	bench := fs.String("benchmark", "BOVA11", "CDI | SELIC | ticker in the base (BOVA11 ≈ Ibovespa, SMAL11, IVVB11)")
	from := fs.String("from", "", "first date, inclusive")
	to := fs.String("to", "", "last date, inclusive")
	bdi := fs.String("bdi", "", "CODBDI filter for the asset")
	market := fs.String("market", "", "TPMERC filter for the asset")
	source := fs.String("source", "adjusted", "asset leg: adjusted | raw")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi compare TICKER [--benchmark BOVA11|CDI|TICKER] [--from D] [--to D]")
		return 2
	}
	p := benchmarks.CompareParams{CodNeg: strings.ToUpper(pos[0]), Benchmark: *bench, CodBDI: *bdi, TpMerc: *market, Source: *source}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	c, err := a.benchmarks().Compare(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(c)
		return 0
	}
	fmt.Fprintf(a.stdout, "%s vs %s · %s → %s · %d common dates · revision %d\n", c.Asset.Name, c.Benchmark.Name, c.From, c.To, c.Observations, c.Revision)
	if c.Benchmark.Describes != "" {
		fmt.Fprintf(a.stdout, "benchmark: %s\n", c.Benchmark.Describes)
	}
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintf(tw, "\t%s (%s)\t%s (%s)\n", c.Asset.Name, c.Asset.Source, c.Benchmark.Name, c.Benchmark.Source)
	fmt.Fprintf(tw, "total return\t%+.2f%%\t%+.2f%%\n", c.Asset.Summary.TotalReturn*100, c.Benchmark.Summary.TotalReturn*100)
	fmt.Fprintf(tw, "CAGR\t%+.2f%%\t%+.2f%%\n", c.Asset.Summary.CAGR*100, c.Benchmark.Summary.CAGR*100)
	fmt.Fprintf(tw, "volatility\t%.2f%%\t%.2f%%\n", c.Asset.Summary.Volatility*100, c.Benchmark.Summary.Volatility*100)
	fmt.Fprintf(tw, "max drawdown\t%.2f%%\t%.2f%%\n", c.Asset.Summary.MaxDrawdown*100, c.Benchmark.Summary.MaxDrawdown*100)
	tw.Flush()
	fmt.Fprintf(a.stdout, "excess return %+.2f pp · relative %+.2f%% · excess CAGR %+.2f pp · beta %.2f · correlation %.2f\n",
		c.ExcessReturn*100, c.RelativeReturn*100, c.ExcessCAGR*100, c.Beta, c.Correlation)
	fmt.Fprintln(a.stdout, "aligned on common dates; facts, not recommendations (ADR-0001)")
	return 0
}
