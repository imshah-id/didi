// Package cli is the local administration interface: imports, inspection and
// conflict resolution. Queries are also available here for debugging, but the
// CLI is a consumer of the query core like any other adapter.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/mcpserver"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
)

// app carries the per-invocation CLI state.
type app struct {
	dataDir       string
	json          bool
	csv           bool
	locale        string // csv dialect: en | br
	stdout        io.Writer
	stderr        io.Writer
	db            *store.DB
	helpRequested bool
}

const usage = `didi — local base of B3 historical quotes

Usage: didi [--data DIR] [--json] <command> [args]

Commands:
  import <file>...        import COTAHIST TXT/ZIP files
  update [dir]            import new files from an incoming dir; --download fetches missing dailies
  status                  revision, coverage, freshness, open conflicts
  imports                 list import history
  conflicts               list conflicts (open by default)
  resolve                 settle conflicts (--accept-incoming | --keep-existing)
  search <text>           find instruments by ticker, name or ISIN
  query <ticker>          daily series (raw); --adjusted for the event-adjusted series
  adjusted <ticker>       event-adjusted daily series (same as query --adjusted)
  events <subcommand>     corporate events: update, list, detect, confirm, add... (didi events -h)
  portfolio <subcommand>  your movements; positions, income, performance (TWR/MWR) derived (didi portfolio -h)
  indicators <ticker>     return, CAGR, volatility, drawdown, moving averages (adjusted by default)
  signals <ticker>        dated factual conditions: distance from averages/52w extremes, drawdown, yield (no advice)
  screen                  instruments whose signals satisfy YOUR criteria (--where, --order); no built-in lists (no advice)
  compare <ticker>        asset vs benchmark (--benchmark BOVA11|CDI|ticker): returns, excess, beta, correlation
  rates update|coverage   Banco Central reference series (CDI, SELIC, IPCA) for benchmarks
  real <ticker>           nominal vs IPCA-deflated return over whole months (--from/--to)
  serve                   read-only JSON API on http://127.0.0.1:8777/v1 (--no-portfolio hides the portfolio routes)
  latest <ticker>...      last observation per ticker
  coverage [ticker]       what the base holds
  backup <dir>            consistent copy of the database and original files (includes the portfolio)
  mcp                     serve the MCP server over stdio (--no-portfolio hides the portfolio tools)
  version                 print version

Global flags:
  --data DIR   data directory (default $DIDI_HOME or ~/.didi)
  --json       machine-readable output
  --csv        CSV output for series commands (query, adjusted, latest, events list, indicators --rolling, signals, screen, and the portfolio reports)
  --locale L   CSV dialect: en (comma, dot) | br (semicolon, comma decimal — Excel/Sheets em português)

Run "didi <command> -h" for command flags.
`

// Main runs the CLI and returns the process exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	a := &app{stdout: stdout, stderr: stderr}
	fs := flag.NewFlagSet("didi", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	fs.StringVar(&a.dataDir, "data", "", "data directory")
	fs.BoolVar(&a.json, "json", false, "JSON output")
	fs.BoolVar(&a.csv, "csv", false, "CSV output (series commands: query, adjusted, latest, events list, indicators --rolling, signals, screen, and the portfolio reports)")
	fs.StringVar(&a.locale, "locale", "en", "CSV dialect: en (comma, dot decimal) | br (semicolon, comma decimal)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return 2
	}
	cmd, rest := rest[0], rest[1:]
	if cmd == "version" {
		if a.printHelp(rest, "didi version") {
			return 0
		}
		fmt.Fprintln(stdout, "didi", Version)
		return 0
	}
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fs.Usage()
		return 0
	}

	dir, err := a.resolveDataDir()
	if err != nil {
		return a.fail(err)
	}
	a.db, err = store.Open(dir)
	if err != nil {
		return a.fail(err)
	}
	defer a.db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	code := a.runCommand(ctx, cmd, rest)
	if code == 2 && a.helpRequested {
		return 0
	}
	return code
}

func (a *app) runCommand(ctx context.Context, cmd string, rest []string) int {
	switch cmd {
	case "import":
		return a.cmdImport(ctx, rest)
	case "update":
		return a.cmdUpdate(ctx, rest)
	case "status":
		return a.cmdStatus(ctx, rest)
	case "imports":
		return a.cmdImports(ctx, rest)
	case "conflicts":
		return a.cmdConflicts(ctx, rest)
	case "resolve":
		return a.cmdResolve(ctx, rest)
	case "search":
		return a.cmdSearch(ctx, rest)
	case "query":
		for _, f := range rest {
			if f == "--adjusted" || f == "-adjusted" {
				return a.cmdAdjusted(ctx, rest)
			}
		}
		return a.cmdQuery(ctx, rest)
	case "adjusted":
		return a.cmdAdjusted(ctx, rest)
	case "events":
		code := a.cmdEvents(ctx, rest)
		if code == 0 && eventsWrite(rest) {
			a.detectorPass(ctx)
		}
		return code
	case "portfolio":
		return a.cmdPortfolio(ctx, rest)
	case "indicators":
		return a.cmdIndicators(ctx, rest)
	case "signals":
		return a.cmdSignals(ctx, rest)
	case "screen":
		return a.cmdScreen(ctx, rest)
	case "compare":
		return a.cmdCompare(ctx, rest)
	case "rates":
		return a.cmdRates(ctx, rest)
	case "real":
		return a.cmdReal(ctx, rest)
	case "serve":
		return a.cmdServe(ctx, rest)
	case "latest":
		return a.cmdLatest(ctx, rest)
	case "coverage":
		return a.cmdCoverage(ctx, rest)
	case "backup":
		return a.cmdBackup(ctx, rest)
	case "mcp":
		return a.cmdMCP(ctx, rest)
	default:
		fmt.Fprintf(a.stderr, "didi: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
}

func (a *app) resolveDataDir() (string, error) {
	if a.dataDir != "" {
		return a.dataDir, nil
	}
	if env := os.Getenv("DIDI_HOME"); env != "" {
		return env, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".didi"), nil
}

func (a *app) fail(err error) int {
	if a.json {
		json.NewEncoder(a.stderr).Encode(map[string]string{"error": err.Error()})
	} else {
		fmt.Fprintln(a.stderr, "didi:", err)
	}
	return 1
}

func (a *app) emit(v any) {
	enc := json.NewEncoder(a.stdout)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func (a *app) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	return fs
}

// parse accepts flags before and after positional arguments ("didi query
// PETR4 --from 2024-01-01"), which the standard flag package does not. It
// returns the positional arguments and whether parsing succeeded. ErrHelp
// stops the command like other parse errors but exits successfully.
func (a *app) parse(fs *flag.FlagSet, args []string) ([]string, bool) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			a.helpRequested = errors.Is(err, flag.ErrHelp)
			return nil, false
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, true
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

// printHelp handles help for commands without their own flag set.
func (a *app) printHelp(args []string, synopsis string) bool {
	if len(args) == 0 || (args[0] != "-h" && args[0] != "--help") {
		return false
	}
	fmt.Fprintln(a.stderr, "usage:", synopsis)
	return true
}

func (a *app) cmdMCP(ctx context.Context, args []string) int {
	fs := a.flags("mcp")
	noPortfolio := fs.Bool("no-portfolio", false, "do not expose the portfolio tools (ADR-0002 D4)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	// Nothing may be written to stdout except protocol frames.
	fmt.Fprintf(a.stderr, "didi mcp: serving %s over stdio (revision ", a.db.Dir)
	if rev, err := store.Revision(ctx, a.db); err == nil {
		fmt.Fprintf(a.stderr, "%d", rev)
	} else {
		fmt.Fprint(a.stderr, "?")
	}
	var pf *portfolio.Service
	if *noPortfolio {
		fmt.Fprintln(a.stderr, "; portfolio tools hidden)")
	} else {
		pf = portfolio.New(a.db)
		fmt.Fprintln(a.stderr, "; portfolio tools on — use --no-portfolio to hide them)")
	}
	if err := mcpserver.Run(ctx, query.New(a.db), events.New(a.db), a.benchmarks(), pf, Version); err != nil && !errors.Is(err, context.Canceled) {
		return a.fail(err)
	}
	return 0
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func statusGlyph(r *ingest.Result) string {
	switch r.Status {
	case ingest.StatusCompleted:
		return "ok  "
	case ingest.StatusNoop:
		return "noop"
	default:
		return "FAIL"
	}
}
