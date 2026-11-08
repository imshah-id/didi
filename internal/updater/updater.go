// Package updater brings the base up to date: it imports every COTAHIST file
// in an incoming directory that is not yet loaded and, optionally, downloads
// the daily files for the weekdays since the last observation.
package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// IncomingDir is the default drop folder inside the data directory.
const IncomingDir = "incoming"

// lookbackDays is how many calendar days before the last observation Run
// re-checks for weekdays without data.
const lookbackDays = 10

// Fetcher downloads the daily file for a date into dir. found=false is not
// an error: the exchange was closed or the file is not published yet.
type Fetcher interface {
	Fetch(ctx context.Context, d civil.Date, dir string) (path string, found bool, err error)
}

// Options control Run.
type Options struct {
	// Dir holds incoming files. Default: <data>/incoming.
	Dir string
	// Download enables fetching missing daily files with Fetcher.
	Download bool
	Fetcher  Fetcher
	// Today bounds the download window. Default: civil.Today().
	Today civil.Date
	// From overrides the start of the window (exclusive). Default: last
	// observation in the base.
	From civil.Date
	// MaxDays caps how many weekdays Run will try to download in one go.
	// Default 30. A larger gap is better served by a monthly/annual file.
	MaxDays int
	// Log receives progress lines; nil discards them.
	Log io.Writer
}

// Report is what Run did.
type Report struct {
	LastDate      civil.Date       `json:"last_date_before"`
	Window        []civil.Date     `json:"window,omitempty"` // weekdays considered for download
	Downloaded    []string         `json:"downloaded"`
	NotAvailable  []string         `json:"not_available"` // no file on the server (holiday / not yet published)
	Skipped       []string         `json:"skipped"`       // already imported (by content), not re-processed
	Imports       []*ingest.Result `json:"imports"`
	Accepted      int64            `json:"accepted"`
	Conflicted    int64            `json:"conflicted"`
	Failed        int              `json:"failed"`
	RevisionAfter int64            `json:"revision_after"`
}

// ErrGapTooLarge is returned when the download window exceeds MaxDays.
var ErrGapTooLarge = errors.New("updater: too many weekdays to download one by one; import a monthly or annual file first, or raise --max-days")

// Run performs the update.
func Run(ctx context.Context, db *store.DB, o Options) (*Report, error) {
	if o.Dir == "" {
		o.Dir = filepath.Join(db.Dir, IncomingDir)
	}
	if o.Today.IsZero() {
		o.Today = civil.Today()
	}
	if o.MaxDays <= 0 {
		o.MaxDays = 30
	}
	if o.Log == nil {
		o.Log = io.Discard
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return nil, err
	}
	rep := &Report{Downloaded: []string{}, NotAvailable: []string{}, Skipped: []string{}, Imports: []*ingest.Result{}}
	im := ingest.New(db)

	if o.Download {
		if o.Fetcher == nil {
			return nil, errors.New("updater: Download requires a Fetcher")
		}
		if err := download(ctx, db, im, o, rep); err != nil {
			return rep, err
		}
	}

	files, err := incomingFiles(o.Dir)
	if err != nil {
		return rep, err
	}
	for _, f := range files {
		if id, seen, err := im.Seen(ctx, f); err != nil {
			return rep, err
		} else if seen {
			rep.Skipped = append(rep.Skipped, fmt.Sprintf("%s (import #%d)", filepath.Base(f), id))
			continue
		}
		fmt.Fprintf(o.Log, "importing %s\n", filepath.Base(f))
		r, err := im.ImportFile(ctx, f)
		if r != nil {
			rep.Imports = append(rep.Imports, r)
			rep.Accepted += r.Accepted
			rep.Conflicted += r.Conflicted
		}
		if err != nil {
			rep.Failed++
			fmt.Fprintf(o.Log, "  failed: %v\n", err)
		}
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
	}
	rep.RevisionAfter, err = store.Revision(ctx, db)
	return rep, err
}

func download(ctx context.Context, db *store.DB, im *ingest.Importer, o Options, rep *Report) error {
	var first, last *string
	if err := db.QueryRowContext(ctx, `SELECT MIN(trade_date), MAX(trade_date) FROM observations`).Scan(&first, &last); err != nil {
		return err
	}
	from := o.From
	if from.IsZero() {
		if last == nil {
			return errors.New("updater: the base is empty; import an annual file first or pass --from")
		}
		from, _ = civil.Parse(*last)
	}
	rep.LastDate = from

	// The gap after the last observation is what we are catching up on.
	gap := civil.WeekdaysBetween(from, o.Today)
	if len(gap) > o.MaxDays {
		return fmt.Errorf("%w (%d weekdays since %s)", ErrGapTooLarge, len(gap), from)
	}

	// Also look back a little: a weekday before the last observation with no
	// rows at all is either a holiday or a file B3 published late. Retrying
	// it costs one request and keeps the base complete. Never look back
	// before the first observation (the base simply starts there).
	start := from.AddDays(-lookbackDays)
	if first != nil {
		if f, _ := civil.Parse(*first); start.Before(f) {
			start = f
		}
	} else {
		start = from
	}
	if start.After(from) {
		start = from
	}

	for _, d := range civil.WeekdaysBetween(start, o.Today) {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM observations WHERE trade_date = ? LIMIT 1)`, d.String()).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		rep.Window = append(rep.Window, d)
		name := dailyName(d)
		if _, err := os.Stat(filepath.Join(o.Dir, name)); err == nil {
			continue // already on disk; the import pass handles it
		}
		if done, err := im.SeenName(ctx, name); err != nil {
			return err
		} else if done {
			continue
		}
		fmt.Fprintf(o.Log, "fetching %s\n", name)
		_, found, err := o.Fetcher.Fetch(ctx, d, o.Dir)
		if err != nil {
			return err
		}
		if found {
			rep.Downloaded = append(rep.Downloaded, name)
		} else {
			rep.NotAvailable = append(rep.NotAvailable, name)
		}
	}
	return nil
}

func dailyName(d civil.Date) string {
	return fmt.Sprintf("COTAHIST_D%02d%02d%04d.ZIP", d.Day, int(d.Month), d.Year)
}

func incomingFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := strings.ToUpper(e.Name())
		if strings.HasPrefix(n, "COTAHIST") && (strings.HasSuffix(n, ".ZIP") || strings.HasSuffix(n, ".TXT")) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}
