package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/phbpx/didi/internal/csvout"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/signals"
	"github.com/phbpx/didi/internal/types/civil"
)

func (a *app) cmdSignals(ctx context.Context, args []string) int {
	fs := a.flags("signals")
	bdi := fs.String("bdi", "", "CODBDI filter (required when the ticker has more than one series)")
	market := fs.String("market", "", "TPMERC filter")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) != 1 {
		fmt.Fprintln(a.stderr, "usage: didi signals TICKER [--bdi 02]")
		return 2
	}
	res, err := signals.New(query.New(a.db), events.New(a.db)).Compute(ctx, signals.Params{CodNeg: strings.ToUpper(pos[0]), CodBDI: *bdi, TpMerc: *market, Today: civil.Today()})
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		return a.csvOut(csvout.Signals(res.Signals))
	}
	fmt.Fprintf(a.stdout, "%s/%s/%s  %s · as of %s (today %s) · revision %d\n", res.Instrument.CodNeg, res.Instrument.TpMerc, res.Instrument.CodBDI,
		res.Instrument.NomRes, res.AsOf, res.Today, res.Revision)
	tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SIGNAL\tVALUE\tWINDOW\tSOURCE\tDETAIL")
	for _, s := range res.Signals {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.Name, formatSignal(s), s.Window, s.Source, detailText(s))
	}
	tw.Flush()
	if len(res.Unavailable) > 0 {
		fmt.Fprintln(a.stdout, "unavailable:")
		for _, u := range res.Unavailable {
			fmt.Fprintf(a.stdout, "  %s — %s\n", u.Name, u.Reason)
		}
	}
	fmt.Fprintln(a.stdout, "facts, not recommendations (ADR-0001)")
	return 0
}

func formatSignal(s signals.Signal) string {
	switch s.Unit {
	case "ratio", "ratio_annualized":
		return fmt.Sprintf("%+.2f%%", s.Value*100)
	case "brl":
		return fmt.Sprintf("R$ %.4f", s.Value)
	case "boolean":
		if s.Value == 1 {
			return "yes"
		}
		return "no"
	default:
		return fmt.Sprintf("%.0f %s", s.Value, s.Unit)
	}
}

func detailText(s signals.Signal) string {
	var parts []string
	for _, k := range []string{"high_date", "low_date", "peak_date", "from", "sma", "count", "com_date", "payment_date", "last_observation"} {
		if v, ok := s.Detail[k]; ok {
			parts = append(parts, fmt.Sprintf("%s=%v", k, v))
		}
	}
	return strings.Join(parts, " ")
}
