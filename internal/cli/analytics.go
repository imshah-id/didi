package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/phbpx/didi/internal/analytics"
	"github.com/phbpx/didi/internal/csvout"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/httpapi"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
)

func (a *app) cmdIndicators(ctx context.Context, args []string) int {
	fs := a.flags("indicators")
	from := fs.String("from", "", "first date, inclusive")
	to := fs.String("to", "", "last date, inclusive")
	bdi := fs.String("bdi", "", "CODBDI filter (required when the ticker has more than one series)")
	market := fs.String("market", "", "TPMERC filter")
	source := fs.String("source", analytics.SourceAdjusted, "adjusted | raw")
	mode := fs.String("mode", events.ModeAll, "adjustment mode: all | stock")
	rolling := fs.Bool("rolling", false, "print the per-day rows (SMA/EMA, rolling vol, drawdown)")
	windows := fs.String("windows", "21,50,200", "moving-average windows")
	volWindow := fs.Int("vol-window", 21, "rolling volatility window")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi indicators TICKER [--from D] [--to D] [--source adjusted|raw] [--rolling]")
		return 2
	}
	p := analytics.Params{CodNeg: strings.ToUpper(pos[0]), CodBDI: *bdi, TpMerc: *market, Source: *source, Mode: *mode, Rolling: *rolling,
		Params: indicators.Params{VolWindow: *volWindow}}
	for _, w := range splitCSV(*windows) {
		n, err := strconv.Atoi(w)
		if err != nil || n <= 0 {
			return a.fail(fmt.Errorf("bad window %q", w))
		}
		p.Windows = append(p.Windows, n)
	}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	res, err := analytics.New(query.New(a.db), events.New(a.db)).Compute(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		if !*rolling {
			return a.fail(fmt.Errorf("--csv for indicators needs --rolling (the summary is a single record; use --json)"))
		}
		return a.csvOut(csvout.Rolling(res.Rolling, p.Windows))
	}
	s := res.Summary
	fmt.Fprintf(a.stdout, "%s/%s/%s  %s · source %s", res.Instrument.CodNeg, res.Instrument.TpMerc, res.Instrument.CodBDI, res.Instrument.NomRes, res.Source)
	if res.Mode != "" {
		fmt.Fprintf(a.stdout, " (mode %s, %d event(s))", res.Mode, res.EventsUsed)
	}
	fmt.Fprintf(a.stdout, " · revision %d\n", res.Revision)
	fmt.Fprintf(a.stdout, "covered       %s → %s · %d observations", s.From, s.To, s.Observations)
	if res.Clipped {
		fmt.Fprintf(a.stdout, " · CLIPPED: %s", res.ClipReason)
	}
	fmt.Fprintln(a.stdout)
	fmt.Fprintf(a.stdout, "price         %.6f → %.6f\n", s.FirstClose, s.LastClose)
	fmt.Fprintf(a.stdout, "total return  %+.2f%%   CAGR %+.2f%% a.a.\n", s.TotalReturn*100, s.CAGR*100)
	fmt.Fprintf(a.stdout, "volatility    %.2f%% a.a. (daily log returns × √%d)\n", s.Volatility*100, firstNonZero(p.TradingDays, 252))
	fmt.Fprintf(a.stdout, "max drawdown  %.2f%% (%s → %s)\n", s.MaxDrawdown*100, s.MaxDrawdownPeak, s.MaxDrawdownLow)
	fmt.Fprintf(a.stdout, "high / low    %.6f (%s) / %.6f (%s)\n", s.High, s.HighDate, s.Low, s.LowDate)
	fmt.Fprintf(a.stdout, "best / worst  %+.2f%% (%s) / %+.2f%% (%s)\n", s.BestDay*100, s.BestDayDate, s.WorstDay*100, s.WorstDayDate)
	if *rolling {
		tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
		hdr := "DATE\tCLOSE\tRET\tCUM\tDD\tVOL"
		for _, w := range p.Windows {
			hdr += fmt.Sprintf("\tSMA%d\tEMA%d", w, w)
		}
		fmt.Fprintln(tw, hdr)
		for _, r := range res.Rolling {
			line := fmt.Sprintf("%s\t%.4f\t%s\t%+.2f%%\t%.2f%%\t%s", r.Date, r.Close, pct(r.Return), r.Cumulative*100, r.Drawdown*100, pct(r.Volatility))
			for _, w := range p.Windows {
				sma, ema := r.Average(w)
				line += fmt.Sprintf("\t%s\t%s", num(sma), num(ema))
			}
			fmt.Fprintln(tw, line)
		}
		tw.Flush()
	}
	fmt.Fprintln(a.stdout, "derived statistics; not net total return — see --json notes")
	return 0
}

func (a *app) cmdServe(ctx context.Context, args []string) int {
	fs := a.flags("serve")
	addr := fs.String("addr", httpapi.DefaultAddr, "listen address")
	allowRemote := fs.Bool("allow-remote", false, "allow a non-loopback address (no authentication!)")
	noPortfolio := fs.Bool("no-portfolio", false, "do not expose the portfolio routes (ADR-0002 D4)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	var pf *portfolio.Service
	if !*noPortfolio {
		pf = portfolio.New(a.db)
	}
	srv := httpapi.New(query.New(a.db), events.New(a.db), a.benchmarks(), pf, Version)
	fmt.Fprintf(a.stderr, "didi serve: read-only JSON API on http://%s/v1 (data %s)\n", *addr, a.db.Dir)
	if *allowRemote && pf != nil {
		// ADR-0002 decorrência (d): the API has no authentication and the
		// portfolio is personal data.
		fmt.Fprintln(a.stderr, "WARNING: --allow-remote exposes your PORTFOLIO (positions, movements, results) to anyone who can reach this address, without authentication. Add --no-portfolio to serve only market data.")
	}
	if err := srv.ListenAndServe(ctx, *addr, *allowRemote); err != nil && !errors.Is(err, context.Canceled) {
		return a.fail(err)
	}
	return 0
}

func pct(p *float64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%+.2f%%", *p*100)
}

func num(p *float64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%.4f", *p)
}

func firstNonZero(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}
