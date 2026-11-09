// Package benchmarks holds reference series (rates from the Banco Central)
// and compares an instrument against a benchmark: a rate index (CDI) or
// another instrument of the base used as an index proxy (BOVA11 ≈ Ibovespa).
package benchmarks

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/analytics"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// Reference series names and their scale.
const (
	SeriesCDI   = "CDI"
	SeriesSelic = "SELIC"
	SeriesIPCA  = "IPCA"
	ValueScale  = 8 // decimals kept for rates
)

// Proxies documents which tickers stand in for which index.
var Proxies = map[string]string{
	"BOVA11": "Ibovespa (ETF proxy: net of fund fees, dividends reinvested inside the fund, tracking error applies)",
	"SMAL11": "Índice Small Cap (ETF proxy)",
	"IVVB11": "S&P 500 in BRL (ETF proxy)",
	"DIVO11": "Índice Dividendos (ETF proxy)",
}

// Service binds the store and the price core.
type Service struct {
	db *store.DB
	qs *query.Service
	ev *events.Service
	an *analytics.Service
}

// New builds the service.
func New(db *store.DB, qs *query.Service, ev *events.Service) *Service {
	return &Service{db: db, qs: qs, ev: ev, an: analytics.New(qs, ev)}
}

// RatePoint is one published rate.
type RatePoint struct {
	Date  civil.Date
	Value string // decimal text, up to 8 decimals
}

// ImportResult summarises one rates import.
type ImportResult struct {
	ImportID  int64      `json:"import_id"`
	Series    string     `json:"series"`
	Status    string     `json:"status"` // completed | noop
	Points    int        `json:"points"`
	Added     int        `json:"added"`
	Unchanged int        `json:"unchanged"`
	Conflicts int        `json:"conflicts"` // same date, different value: existing kept
	First     civil.Date `json:"first"`
	Last      civil.Date `json:"last"`
	Revision  int64      `json:"revision"`
	Note      string     `json:"note,omitempty"`
}

// ImportRates stores points of a reference series (RF-25). raw is the source
// payload, hashed for idempotence and preserved under originals/bcb.
func (s *Service) ImportRates(ctx context.Context, series string, points []RatePoint, raw []byte, sourceName string) (*ImportResult, error) {
	series = strings.ToUpper(series)
	sum := sha256.Sum256(raw)
	sha := hex.EncodeToString(sum[:])
	res := &ImportResult{Series: series, Points: len(points)}
	if len(points) > 0 {
		res.First, res.Last = points[0].Date, points[len(points)-1].Date
	}

	var prev int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM imports WHERE sha256 = ? AND status = 'completed' AND kind = 'bcb_sgs' ORDER BY id DESC LIMIT 1`, sha).Scan(&prev)
	if err == nil {
		res.Status = "noop"
		res.Note = fmt.Sprintf("identical payload already imported as #%d", prev)
		res.Revision, _ = store.Revision(ctx, s.db)
		now := store.Now()
		out, err := s.db.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, finished_at, status, note)
			VALUES ('bcb_sgs', ?, ?, ?, ?, ?, ?, 'noop', ?)`, sourceName, sourceName, sha, len(raw), now, now, res.Note)
		if err != nil {
			return nil, err
		}
		res.ImportID, _ = out.LastInsertId()
		return res, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out, err := tx.ExecContext(ctx, `INSERT INTO imports(kind, file_name, source_path, sha256, size_bytes, started_at, status, records_total)
		VALUES ('bcb_sgs', ?, ?, ?, ?, ?, 'failed', ?)`, sourceName, sourceName, sha, len(raw), store.Now(), len(points))
	if err != nil {
		return nil, err
	}
	res.ImportID, _ = out.LastInsertId()

	for _, p := range points {
		v, err := parseScaled(p.Value)
		if err != nil {
			return nil, fmt.Errorf("benchmarks: %s %s: %w", series, p.Date, err)
		}
		var existing int64
		err = tx.QueryRowContext(ctx, `SELECT value FROM reference_series WHERE series = ? AND date = ?`, series, p.Date.String()).Scan(&existing)
		switch {
		case err == nil && existing == v:
			res.Unchanged++
		case err == nil:
			res.Conflicts++ // keep the existing value (PRD §6)
		case errors.Is(err, sql.ErrNoRows):
			if _, err := tx.ExecContext(ctx, `INSERT INTO reference_series(series, date, value, import_id) VALUES (?, ?, ?, ?)`, series, p.Date.String(), v, res.ImportID); err != nil {
				return nil, err
			}
			res.Added++
		default:
			return nil, err
		}
	}
	stored, err := s.preserve(raw, sha, series, res)
	if err != nil {
		return nil, err
	}
	res.Revision, err = store.Revision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if res.Added > 0 {
		if res.Revision, err = store.BumpRevision(ctx, tx); err != nil {
			return nil, err
		}
	}
	note := fmt.Sprintf("%s: %d points, %d added, %d unchanged, %d conflicts", series, len(points), res.Added, res.Unchanged, res.Conflicts)
	if _, err := tx.ExecContext(ctx, `UPDATE imports SET finished_at = ?, status = 'completed', stored_path = ?, revision = ?, accepted = ?, duplicated = ?, conflicted = ?, note = ? WHERE id = ?`,
		store.Now(), stored, res.Revision, res.Added, res.Unchanged, res.Conflicts, note, res.ImportID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	res.Status = "completed"
	res.Note = note
	return res, nil
}

func (s *Service) preserve(raw []byte, sha, series string, res *ImportResult) (string, error) {
	if s.db.Dir == ":memory:" {
		return "", nil
	}
	dir := s.db.OriginalsPath("bcb")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s_%s_%s_%s.json", sha[:16], strings.ToLower(series), res.First.Compact(), res.Last.Compact())
	dst := filepath.Join(dir, name)
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}
	return dst, os.WriteFile(dst, raw, 0o644)
}

// parseScaled converts "0.050788" to an integer scaled by 10^ValueScale.
func parseScaled(s string) (int64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, frac, _ := strings.Cut(s, ".")
	if intPart == "" {
		intPart = "0"
	}
	if len(frac) > ValueScale {
		if strings.Trim(frac[ValueScale:], "0") != "" {
			return 0, fmt.Errorf("more than %d decimals in %q", ValueScale, s)
		}
		frac = frac[:ValueScale]
	}
	frac += strings.Repeat("0", ValueScale-len(frac))
	n, err := strconv.ParseInt(intPart+frac, 10, 64)
	if err != nil {
		return 0, err
	}
	if neg {
		n = -n
	}
	return n, nil
}

// SeriesCoverage describes one stored reference series.
type SeriesCoverage struct {
	Series string     `json:"series"`
	First  civil.Date `json:"first"`
	Last   civil.Date `json:"last"`
	Points int64      `json:"points"`
}

// Coverage lists the reference series in the base.
func (s *Service) Coverage(ctx context.Context) ([]SeriesCoverage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT series, MIN(date), MAX(date), COUNT(*) FROM reference_series GROUP BY series ORDER BY series`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SeriesCoverage{}
	for rows.Next() {
		var c SeriesCoverage
		var first, last string
		if err := rows.Scan(&c.Series, &first, &last, &c.Points); err != nil {
			return nil, err
		}
		c.First, _ = civil.Parse(first)
		c.Last, _ = civil.Parse(last)
		out = append(out, c)
	}
	return out, rows.Err()
}

// LastDate returns the last stored date of a series (zero if none).
func (s *Service) LastDate(ctx context.Context, series string) (civil.Date, error) {
	var last sql.NullString
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(date) FROM reference_series WHERE series = ?`, strings.ToUpper(series)).Scan(&last); err != nil {
		return civil.Date{}, err
	}
	if !last.Valid {
		return civil.Date{}, nil
	}
	return civil.Parse(last.String)
}

// RateIndex builds the accumulated index of a daily-rate series between from
// and to (inclusive; zero = open): index_t = Π_{i ≤ t} (1 + rate_i/100),
// starting at 1 before the first point. Investing at the close of day a
// therefore earns index_b/index_a (RF-26).
func (s *Service) RateIndex(ctx context.Context, series string, from, to civil.Date) ([]indicators.Point, error) {
	where := "series = ?"
	args := []any{strings.ToUpper(series)}
	if !from.IsZero() {
		where += " AND date >= ?"
		args = append(args, from.String())
	}
	if !to.IsZero() {
		where += " AND date <= ?"
		args = append(args, to.String())
	}
	rows, err := s.db.QueryContext(ctx, `SELECT date, value FROM reference_series WHERE `+where+` ORDER BY date`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []indicators.Point
	idx := 1.0
	for rows.Next() {
		var d string
		var v int64
		if err := rows.Scan(&d, &v); err != nil {
			return nil, err
		}
		idx *= 1 + float64(v)/math.Pow10(ValueScale)/100
		date, _ := civil.Parse(d)
		out = append(out, indicators.Point{Date: date, Close: idx})
	}
	return out, rows.Err()
}

// --- comparison ---------------------------------------------------------------

// CompareParams select the two legs.
type CompareParams struct {
	CodNeg    string
	TpMerc    string
	CodBDI    string
	Benchmark string // CDI | SELIC | ticker in the base (e.g. BOVA11)
	From      civil.Date
	To        civil.Date
	Source    string // asset leg: adjusted (default) | raw
}

// Leg is one side of the comparison.
type Leg struct {
	Name       string             `json:"name"`
	Kind       string             `json:"kind"`   // instrument | rate_index
	Source     string             `json:"source"` // adjusted | raw | rates
	Describes  string             `json:"describes,omitempty"`
	EventsUsed int                `json:"events_used,omitempty"`
	Summary    indicators.Summary `json:"summary"`
}

// Comparison is the answer (RF-27).
type Comparison struct {
	Revision       int64      `json:"revision"`
	From           civil.Date `json:"from"`
	To             civil.Date `json:"to"`
	Observations   int        `json:"observations"` // common dates
	Asset          Leg        `json:"asset"`
	Benchmark      Leg        `json:"benchmark"`
	ExcessReturn   float64    `json:"excess_return"`   // asset − benchmark (total return difference)
	RelativeReturn float64    `json:"relative_return"` // (1+asset)/(1+benchmark) − 1
	ExcessCAGR     float64    `json:"excess_cagr"`
	Beta           float64    `json:"beta"`
	Correlation    float64    `json:"correlation"`
	Notes          []string   `json:"notes"`
}

// Notes travel with every comparison.
var Notes = []string{
	"Both legs are aligned on their common dates only; nothing is interpolated. 'observations' is the number of common dates and 'from'/'to' the effective window.",
	"The asset leg uses the event-adjusted series (mode all) unless source=raw; a ticker benchmark always uses its adjusted series. The CDI leg is an index accumulated from the Banco Central daily rates (gross, no tax).",
	"ETF benchmarks (BOVA11, SMAL11, IVVB11) are proxies for their indexes: fund fees, internal dividend reinvestment and tracking error make them differ from the official index.",
	"Beta and correlation are computed on daily simple returns of the aligned dates. Excess return is a difference of total returns; relative return compounds them. None of this is a recommendation (ADR-0001).",
}

// ErrNoOverlap is returned when the legs share fewer than two dates.
var ErrNoOverlap = errors.New("benchmarks: fewer than 2 common dates between asset and benchmark")

// ErrNoRates is returned when a rate series (CDI, SELIC) is missing from the base.
var ErrNoRates = errors.New("benchmarks: no rates in the base; run `didi rates update`")

// Compare runs the comparison.
func (s *Service) Compare(ctx context.Context, p CompareParams) (*Comparison, error) {
	if p.CodNeg == "" {
		return nil, errors.New("benchmarks: codneg is required")
	}
	if p.Benchmark == "" {
		p.Benchmark = "BOVA11"
	}
	bench := strings.ToUpper(strings.TrimSpace(p.Benchmark))
	if p.Source == "" {
		p.Source = analytics.SourceAdjusted
	}

	asset, err := s.an.Compute(ctx, analytics.Params{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI, From: p.From, To: p.To, Source: p.Source, Rolling: true})
	if err != nil {
		return nil, err
	}
	assetLeg := Leg{Name: asset.Instrument.CodNeg, Kind: "instrument", Source: asset.Source, EventsUsed: asset.EventsUsed}
	cmp, err := s.CompareSeries(ctx, assetLeg, toPoints(asset.Rolling), bench, p.From, p.To)
	if err != nil {
		return nil, err
	}
	cmp.Revision = asset.Revision
	return cmp, nil
}

// CompareSeries compares any index-like series (an instrument, a portfolio's
// TWR index) with a benchmark on their common dates. The caller fills
// Revision. Dates in the series must be base trading dates for the alignment
// to find them.
func (s *Service) CompareSeries(ctx context.Context, assetLeg Leg, aPts []indicators.Point, benchmark string, from, to civil.Date) (*Comparison, error) {
	bench := strings.ToUpper(strings.TrimSpace(benchmark))
	if bench == "" {
		bench = "BOVA11"
	}
	var bPts []indicators.Point
	var err error
	benchLeg := Leg{Name: bench}
	switch bench {
	case SeriesCDI, SeriesSelic:
		benchLeg.Kind, benchLeg.Source = "rate_index", "rates"
		benchLeg.Describes = bench + " accumulated from Banco Central daily rates"
		bPts, err = s.RateIndex(ctx, bench, from, to)
		if err != nil {
			return nil, err
		}
		if len(bPts) == 0 {
			return nil, fmt.Errorf("%w (%s)", ErrNoRates, bench)
		}
	default:
		b, err := s.an.Compute(ctx, analytics.Params{CodNeg: bench, From: from, To: to, Rolling: true})
		if err != nil {
			return nil, fmt.Errorf("benchmark %s: %w", bench, err)
		}
		benchLeg.Kind, benchLeg.Source, benchLeg.EventsUsed = "instrument", b.Source, b.EventsUsed
		if d, ok := Proxies[bench]; ok {
			benchLeg.Describes = d
		}
		bPts = toPoints(b.Rolling)
	}

	a, b := align(aPts, bPts)
	if len(a) < 2 {
		return nil, ErrNoOverlap
	}
	assetLeg.Summary = indicators.Summarize(a, indicators.Params{})
	benchLeg.Summary = indicators.Summarize(b, indicators.Params{})
	cmp := &Comparison{From: a[0].Date, To: a[len(a)-1].Date, Observations: len(a), Asset: assetLeg, Benchmark: benchLeg, Notes: Notes}
	cmp.ExcessReturn = assetLeg.Summary.TotalReturn - benchLeg.Summary.TotalReturn
	cmp.RelativeReturn = (1+assetLeg.Summary.TotalReturn)/(1+benchLeg.Summary.TotalReturn) - 1
	cmp.ExcessCAGR = assetLeg.Summary.CAGR - benchLeg.Summary.CAGR
	if benchLeg.Kind == "rate_index" {
		// A daily rate index is almost constant: its return variance is
		// noise, and beta/correlation against it are meaningless.
		cmp.Notes = append(append([]string{}, Notes...), "Beta and correlation are omitted (zero) for rate-index benchmarks: a rate index has no meaningful daily variance.")
	} else {
		cmp.Beta, cmp.Correlation = betaCorr(a, b)
	}
	return cmp, nil
}

func toPoints(rows []indicators.Row) []indicators.Point {
	out := make([]indicators.Point, 0, len(rows))
	for _, r := range rows {
		out = append(out, indicators.Point{Date: r.Date, Close: r.Close})
	}
	return out
}

// align keeps only the dates present in both series, ascending.
func align(a, b []indicators.Point) ([]indicators.Point, []indicators.Point) {
	bm := map[civil.Date]float64{}
	for _, p := range b {
		bm[p.Date] = p.Close
	}
	var oa, ob []indicators.Point
	for _, p := range a {
		if v, ok := bm[p.Date]; ok && p.Close > 0 && v > 0 {
			oa = append(oa, p)
			ob = append(ob, indicators.Point{Date: p.Date, Close: v})
		}
	}
	sort.SliceStable(oa, func(i, j int) bool { return oa[i].Date.Before(oa[j].Date) })
	sort.SliceStable(ob, func(i, j int) bool { return ob[i].Date.Before(ob[j].Date) })
	return oa, ob
}

// betaCorr computes beta (cov/var) and Pearson correlation of daily simple
// returns.
func betaCorr(a, b []indicators.Point) (beta, corr float64) {
	n := len(a) - 1
	if n < 2 {
		return 0, 0
	}
	ra, rb := make([]float64, n), make([]float64, n)
	for i := 1; i <= n; i++ {
		ra[i-1] = a[i].Close/a[i-1].Close - 1
		rb[i-1] = b[i].Close/b[i-1].Close - 1
	}
	ma, mb := mean(ra), mean(rb)
	var cov, va, vb float64
	for i := 0; i < n; i++ {
		cov += (ra[i] - ma) * (rb[i] - mb)
		va += (ra[i] - ma) * (ra[i] - ma)
		vb += (rb[i] - mb) * (rb[i] - mb)
	}
	if vb > 0 {
		beta = cov / vb
	}
	if va > 0 && vb > 0 {
		corr = cov / math.Sqrt(va*vb)
	}
	return beta, corr
}

func mean(xs []float64) float64 {
	var t float64
	for _, x := range xs {
		t += x
	}
	return t / float64(len(xs))
}
