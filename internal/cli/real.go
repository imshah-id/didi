package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/phbpx/didi/internal/benchmarks"
)

func (a *app) cmdReal(ctx context.Context, args []string) int {
	fs := a.flags("real")
	from := fs.String("from", "", "first date, inclusive")
	to := fs.String("to", "", "last date, inclusive")
	bdi := fs.String("bdi", "", "CODBDI filter")
	market := fs.String("market", "", "TPMERC filter")
	source := fs.String("source", "adjusted", "nominal leg: adjusted | raw")
	series := fs.String("series", benchmarks.SeriesIPCA, "deflator series (IPCA)")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi real TICKER [--from D] [--to D] [--source adjusted|raw]")
		return 2
	}
	p := benchmarks.RealParams{CodNeg: strings.ToUpper(pos[0]), CodBDI: *bdi, TpMerc: *market, Source: *source, Series: strings.ToUpper(*series)}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	r, err := a.benchmarks().RealReturn(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(r)
		return 0
	}
	fmt.Fprintf(a.stdout, "%s  %s · source %s · %s → %s · revision %d\n", r.Instrument.CodNeg, r.Instrument.NomRes, r.Source, r.From, r.To, r.Revision)
	if r.Clipped {
		fmt.Fprintf(a.stdout, "CLIPPED: %s\n", r.ClipReason)
	}
	fmt.Fprintf(a.stdout, "nominal       %+.2f%%  (CAGR %+.2f%% a.a.)\n", r.Nominal.TotalReturn*100, r.Nominal.CAGR*100)
	fmt.Fprintf(a.stdout, "inflation     %+.2f%%  %s, %d whole month(s) %s → %s (published through %s)\n", r.Inflation.Accumulated*100, r.Inflation.Series,
		r.Inflation.Months, ym(r.Inflation.FromMonth), ym(r.Inflation.ToMonth), ym(r.Inflation.LastPublished))
	fmt.Fprintf(a.stdout, "real          %+.2f%%  (CAGR %+.2f%% a.a.)\n", r.RealTotalReturn*100, r.RealCAGR*100)
	fmt.Fprintln(a.stdout, "real = (1+nominal)/(1+inflation) − 1; gross, no tax, no reinvestment; not a recommendation (ADR-0001)")
	return 0
}

func ym(d interface {
	IsZero() bool
	String() string
}) string {
	if d.IsZero() {
		return "-"
	}
	return d.String()[:7]
}
