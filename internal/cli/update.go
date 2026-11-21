package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/phbpx/didi/internal/b3source"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/updater"
)

func (a *app) cmdUpdate(ctx context.Context, args []string) int {
	fs := a.flags("update")
	download := fs.Bool("download", false, "fetch missing daily files from B3 for the weekdays since the last observation")
	from := fs.String("from", "", "start of the download window (exclusive, YYYY-MM-DD); default: last observation")
	maxDays := fs.Int("max-days", 30, "refuse to download more weekdays than this in one run")
	withEvents := fs.Bool("events", false, "also update corporate events from the CVM (indexes of the current and previous year, new PDFs); fetches from the CVM only together with --download, otherwise processes what is already in <data>/incoming/cvm")
	noDetect := fs.Bool("no-detect", false, "do not run the price-jump detector after the load")
	withRates := fs.Bool("rates", false, "also update the CDI and IPCA series from the Banco Central (for benchmarks and real returns)")
	pos, ok := a.parse(fs, args)
	if !ok {
		return 2
	}
	defer func() {
		if *withRates {
			res, err := a.runRatesUpdate(ctx, []string{"CDI", "IPCA"})
			if a.json && res != nil {
				a.emit(res)
			} else if res != nil {
				a.printRates(res)
			}
			if err != nil {
				a.fail(err)
			}
		}
		if *withEvents {
			y := time.Now().Year()
			rep, err := a.runEventsUpdate(ctx, events.New(a.db), []int{y - 1, y}, *download, 0, false)
			if a.json && rep != nil {
				a.emit(rep)
			} else if rep != nil {
				a.printEventsUpdate(rep)
			}
			if err != nil {
				a.fail(err)
			}
		}
		// Once, after quotes and events are in: the evidence of a proposal
		// depends on both (PRD-F13 §3.2).
		if !*noDetect {
			a.detectorPass(ctx)
		}
	}()
	o := updater.Options{Download: *download, MaxDays: *maxDays, Log: a.stderr}
	if len(pos) > 0 {
		o.Dir = pos[0]
	}
	if *from != "" {
		d, err := civil.Parse(*from)
		if err != nil {
			return a.fail(err)
		}
		o.From = d
	}
	if *download {
		o.Fetcher = b3source.New(Version)
	}
	rep, err := updater.Run(ctx, a.db, o)
	if a.json && rep != nil {
		a.emit(rep)
	}
	if err != nil {
		if errors.Is(err, updater.ErrGapTooLarge) {
			fmt.Fprintln(a.stderr, "hint: download COTAHIST_A<year>.ZIP or COTAHIST_M<mm><year>.ZIP manually into the incoming dir and run 'didi update' again")
		}
		return a.fail(err)
	}
	if !a.json {
		a.printUpdate(rep)
	}
	if rep.Failed > 0 {
		return 1
	}
	return 0
}

func (a *app) printUpdate(rep *updater.Report) {
	if len(rep.Window) > 0 {
		fmt.Fprintf(a.stdout, "window: %d weekday(s) after %s · downloaded %d · not available %d",
			len(rep.Window), rep.LastDate, len(rep.Downloaded), len(rep.NotAvailable))
		if len(rep.NotAvailable) > 0 {
			fmt.Fprintf(a.stdout, " (%s)", strings.Join(rep.NotAvailable, ", "))
		}
		fmt.Fprintln(a.stdout)
	}
	for _, r := range rep.Imports {
		a.printImportResult(r)
	}
	if len(rep.Skipped) > 0 {
		fmt.Fprintf(a.stdout, "skipped %d already-imported file(s)\n", len(rep.Skipped))
	}
	if len(rep.Imports) == 0 {
		fmt.Fprintln(a.stdout, "nothing new to import")
	}
	fmt.Fprintf(a.stdout, "accepted %d · conflicted %d · failed %d · base revision %d\n",
		rep.Accepted, rep.Conflicted, rep.Failed, rep.RevisionAfter)
}

func (a *app) cmdStatus(ctx context.Context, args []string) int {
	fs := a.flags("status")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	st, err := query.New(a.db).Status(ctx, civil.Today())
	if err != nil {
		return a.fail(err)
	}
	book, err := portfolio.New(a.db).Summary(ctx)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(struct {
			*query.Status
			Portfolio *portfolio.BookSummary `json:"portfolio"`
		}{st, book})
		return 0
	}
	defer func() {
		if book.Movements == 0 {
			fmt.Fprintln(a.stdout, "portfolio     no movements (didi portfolio add ...)")
		} else {
			fmt.Fprintf(a.stdout, "portfolio     %d portfolio(s) · %d movement(s) · %s → %s\n", book.Portfolios, book.Movements, book.FirstDate, book.LastDate)
		}
	}()
	fmt.Fprintf(a.stdout, "data dir      %s\n", a.db.Dir)
	fmt.Fprintf(a.stdout, "revision      %d\n", st.Revision)
	if st.Observations == 0 {
		fmt.Fprintln(a.stdout, "observations  0 (empty base; run 'didi import <file>')")
		return 0
	}
	fmt.Fprintf(a.stdout, "coverage      %s → %s · %d instruments · %d observations\n", st.FirstDate, st.LastDate, st.Instruments, st.Observations)
	fmt.Fprintf(a.stdout, "freshness     last trading day in base is %d weekday(s) before today (%s)\n", st.WeekdaysBehind, st.Today)
	fmt.Fprintf(a.stdout, "imports       %d (%d failed), last completed %s\n", st.Imports, st.FailedImports, st.LastImportAt)
	fmt.Fprintf(a.stdout, "conflicts     %d open\n", st.OpenConflicts)
	if st.WeekdaysBehind > 1 {
		fmt.Fprintln(a.stdout, "hint: didi update --download")
	}
	if st.OpenConflicts > 0 {
		fmt.Fprintln(a.stdout, "hint: didi conflicts")
	}
	return 0
}
