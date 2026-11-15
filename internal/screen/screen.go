// Package screen answers "which instruments are in this condition?" over the
// signals of PRD-F8 (PRD-F12, ADR-0001 Emenda 1, rule 2-A).
//
// The boundaries are the whole point of the package:
//
//   - every criterion compares ONE signal with a threshold given by the
//     caller, and criteria combine only by conjunction;
//   - the result is ordered by at most ONE signal, asked for by the caller;
//     without it the order is alphabetical by ticker;
//   - there are no built-in thresholds, lists or combinations;
//   - the universe is declared and instruments that could not be evaluated
//     are counted with the reason: absence is not zero.
//
// Nothing here weighs, sums or counts signals. Do not add that.
package screen

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/signals"
	"github.com/phbpx/didi/internal/types/civil"
)

// Defaults of the universe and of paging (PRD-F12 §2).
const (
	DefaultCodBDI       = "02" // round lot
	DefaultMaxStaleDays = 5
	DefaultLimit        = 25
	MaxLimit            = 100
	maxWorkers          = 8
)

// Rule is quoted by every validation error so the caller learns why.
const Rule = "ADR-0001 rule 2-A"

// Ops are the accepted comparison operators.
var Ops = []string{">=", "<=", ">", "<", "="}

// Context are the signals shown in every row besides the ones the caller
// named, so that a single number (a yield, say) is never read alone.
var Context = []string{"last_close", "median_volume_21d", "distributions_count_12m"}

// Criterion compares one signal with a threshold given by the caller.
type Criterion struct {
	Signal string  `json:"signal"`
	Op     string  `json:"op"`
	Value  float64 `json:"value"`
}

func (c Criterion) String() string {
	return c.Signal + c.Op + strconv.FormatFloat(c.Value, 'f', -1, 64)
}

func (c Criterion) holds(v float64) bool {
	switch c.Op {
	case ">=":
		return v >= c.Value
	case "<=":
		return v <= c.Value
	case ">":
		return v > c.Value
	case "<":
		return v < c.Value
	default:
		return v == c.Value
	}
}

// Order sorts the result by one signal.
type Order struct {
	Signal    string `json:"signal"`
	Direction string `json:"direction"` // asc | desc
}

// Params drive Compute.
type Params struct {
	Criteria []Criterion
	Order    *Order
	// TpMerc defaults to the cash market.
	TpMerc string
	// CodBDI defaults to the round lot ("02") unless Tickers is given.
	CodBDI string
	// Tickers, when set, restricts the universe to these tickers.
	Tickers []string
	// MaxStaleDays drops instruments whose last observation is more than
	// this many weekdays before the last trading day of the base. Nil means
	// DefaultMaxStaleDays.
	MaxStaleDays *int
	Limit        int
	Cursor       string
	// Today anchors "days since"; default civil.Today().
	Today civil.Date
}

// Universe declares what was looked at.
type Universe struct {
	TpMerc       string   `json:"tpmerc"`
	CodBDI       string   `json:"codbdi,omitempty"`
	Tickers      []string `json:"tickers,omitempty"`
	MaxStaleDays int      `json:"max_stale_days"`
	// ReferenceDate is the last trading day of the base for this market;
	// staleness is measured against it, not against today.
	ReferenceDate  civil.Date `json:"reference_date"`
	Size           int        `json:"size"`           // instruments evaluated or attempted
	ExcludedStale  int        `json:"excluded_stale"` // matched the filter but stopped trading
	UnknownTickers []string   `json:"unknown_tickers"`
}

// NotEvaluated counts instruments of the universe that are in neither side of
// the criteria because a signal they need does not exist for them.
type NotEvaluated struct {
	Reason  string `json:"reason"`
	Count   int    `json:"count"`
	Example string `json:"example"` // one instrument and its specific reason
}

// Value is one signal of one row.
type Value struct {
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	Window string  `json:"window,omitempty"`
}

// Row is one instrument that satisfies every criterion.
type Row struct {
	CodNeg  string           `json:"codneg"`
	CodBDI  string           `json:"codbdi"`
	ISIN    string           `json:"isin"`
	Name    string           `json:"name"`
	Especi  string           `json:"especi"`
	AsOf    civil.Date       `json:"as_of"` // last observation of this instrument
	Signals map[string]Value `json:"signals"`
}

// Result is the answer.
type Result struct {
	Revision int64      `json:"revision"`
	Today    civil.Date `json:"today"`
	// Summary states, in one sentence meant to be repeated to the user, what
	// was looked at, how many instruments satisfy the criteria and how many
	// could not be evaluated and why.
	Summary      string         `json:"summary"`
	Universe     Universe       `json:"universe"`
	Criteria     []Criterion    `json:"criteria"`
	OrderedBy    *Order         `json:"ordered_by"` // null = alphabetical by ticker
	Columns      []string       `json:"columns"`    // signals present in rows, in display order
	Matched      int            `json:"matched"`    // rows satisfying the criteria, before paging
	NotEvaluated []NotEvaluated `json:"not_evaluated"`
	Rows         []Row          `json:"rows"`
	NextCursor   string         `json:"next_cursor,omitempty"`
	Notes        []string       `json:"notes"`
}

// Notes travel with every result.
var Notes = []string{
	"When you present this result, repeat 'summary': how many instruments were looked at and how the universe was defined, how many satisfy the criteria, how many could not be evaluated and why. Showing tickers without it hides what was left out.",
	"These are the instruments of the declared universe that satisfy criteria chosen by the caller. The base holds no built-in thresholds or lists; selecting, weighing and concluding is not done here (ADR-0001 rule 2-A).",
	"Each value is a dated fact (see 'as_of' per row). The order is alphabetical by ticker unless 'ordered_by' names the one signal the caller asked for; it is an order of that fact, not of merit.",
	"'not_evaluated' counts instruments for which a signal used in the criteria or the order does not exist. They neither satisfy nor fail the criteria: absence is not zero.",
	"The base has no sector or industry classification and no fundamentals (earnings, payout, debt): sector diversification and the sustainability of a distribution cannot be checked here.",
}

// EventNote is added when a criterion or the order uses a signal derived
// from cash events.
const EventNote = "Signals built on cash distributions reflect only confirmed events in the base: CVM documents since October 2022 for companies, and manual imports (`didi events import-csv`) for FIIs, BDRs and ETFs, which have no automatic source. " +
	"A trailing yield describes the last 365 days at the last close; it rises when the price falls and with one-off distributions, and says nothing about future payments. Read it with 'distributions_count_12m'."

var eventSignals = []string{"trailing_distributions_12m", "distributions_count_12m", "trailing_yield_12m"}

// Service evaluates screens and keeps the computed signals in memory for the
// current (revision, today), so that successive screens reuse them.
type Service struct {
	qs *query.Service
	sg *signals.Service

	mu       sync.Mutex
	key      cacheKey
	cache    map[int64]cached
	computed int64
}

type cacheKey struct {
	rev   int64
	today civil.Date
}

type cached struct {
	res *signals.Result
	err error
}

// New builds the service.
func New(qs *query.Service, sg *signals.Service) *Service {
	return &Service{qs: qs, sg: sg}
}

// Computations reports how many per-instrument signal computations ran since
// the service was created (cache hits are not counted).
func (s *Service) Computations() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.computed
}

// Validate checks the criteria and the order against rule 2-A.
func Validate(criteria []Criterion, order *Order) error {
	for _, c := range criteria {
		if err := checkSignal(c.Signal); err != nil {
			return err
		}
		if !slices.Contains(Ops, c.Op) {
			return fmt.Errorf("screen: operator %q is not accepted; use one of %s (%s: one signal against one threshold)", c.Op, strings.Join(Ops, " "), Rule)
		}
		if math.IsNaN(c.Value) || math.IsInf(c.Value, 0) {
			return fmt.Errorf("screen: threshold of %s is not a finite number", c.Signal)
		}
	}
	if order != nil {
		if strings.ContainsAny(order.Signal, ",;+ ") {
			return fmt.Errorf("screen: order %q names more than one signal; the result is ordered by at most one (%s)", order.Signal, Rule)
		}
		if err := checkSignal(order.Signal); err != nil {
			return err
		}
		if order.Direction != "asc" && order.Direction != "desc" {
			return fmt.Errorf("screen: order direction must be 'asc' or 'desc', got %q", order.Direction)
		}
	}
	return nil
}

func checkSignal(name string) error {
	if signals.IsScalar(name) {
		return nil
	}
	if name == "last_distribution" || name == "upcoming_payments" {
		return fmt.Errorf("screen: %q is a structured signal and cannot be compared with a threshold; use get_signals / `didi signals` for it", name)
	}
	return fmt.Errorf("screen: %q is not a signal; each criterion names exactly one of: %s (%s: no expressions between signals)", name, strings.Join(signals.Scalar, ", "), Rule)
}

// ParseCriterion reads "signal>=0.06". Anything that is not one signal, one
// operator and one number is rejected.
func ParseCriterion(text string) (Criterion, error) {
	t := strings.TrimSpace(text)
	i := strings.IndexAny(t, "<>=!")
	if i <= 0 {
		return Criterion{}, fmt.Errorf("screen: criterion %q must be SIGNAL OP NUMBER, e.g. SIGNAL>=0.05; operators: %s", text, strings.Join(Ops, " "))
	}
	c := Criterion{Signal: strings.TrimSpace(t[:i])}
	rest := t[i:]
	for _, op := range Ops { // two-character operators come first
		if strings.HasPrefix(rest, op) {
			c.Op = op
			break
		}
	}
	if c.Op == "" {
		return Criterion{}, fmt.Errorf("screen: criterion %q has no accepted operator; use one of %s", text, strings.Join(Ops, " "))
	}
	num := strings.TrimSpace(rest[len(c.Op):])
	v, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return Criterion{}, fmt.Errorf("screen: threshold %q in %q is not a number; a criterion compares one signal with one number (%s)", num, text, Rule)
	}
	c.Value = v
	return c, Validate([]Criterion{c}, nil)
}

// ParseOrder reads "signal:asc" or "signal:desc". The direction is explicit.
func ParseOrder(text string) (*Order, error) {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil, nil
	}
	if strings.ContainsAny(t, ",;+ ") {
		return nil, fmt.Errorf("screen: order %q names more than one signal; the result is ordered by at most one (%s)", text, Rule)
	}
	name, dir, ok := strings.Cut(t, ":")
	if !ok {
		return nil, fmt.Errorf("screen: order %q needs an explicit direction: %s:asc or %s:desc", text, t, t)
	}
	o := &Order{Signal: name, Direction: strings.ToLower(dir)}
	return o, Validate(nil, o)
}

type screenCursor struct {
	Rev    int64  `json:"r"`
	Today  string `json:"t"`
	Offset int    `json:"o"`
	Hash   uint64 `json:"h"`
}

// Compute evaluates the screen.
func (s *Service) Compute(ctx context.Context, p Params) (*Result, error) {
	if err := Validate(p.Criteria, p.Order); err != nil {
		return nil, err
	}
	if p.Today.IsZero() {
		p.Today = civil.Today()
	}
	limit := p.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	uni := Universe{TpMerc: p.TpMerc, CodBDI: p.CodBDI, MaxStaleDays: DefaultMaxStaleDays, UnknownTickers: []string{}}
	if uni.TpMerc == "" {
		uni.TpMerc = cotahist.MarketCash
	}
	if p.MaxStaleDays != nil {
		if *p.MaxStaleDays < 0 {
			return nil, errors.New("screen: max stale days cannot be negative")
		}
		uni.MaxStaleDays = *p.MaxStaleDays
	}
	for _, t := range p.Tickers {
		if t = strings.ToUpper(strings.TrimSpace(t)); t != "" && !slices.Contains(uni.Tickers, t) {
			uni.Tickers = append(uni.Tickers, t)
		}
	}
	sort.Strings(uni.Tickers)
	if uni.CodBDI == "" && len(uni.Tickers) == 0 {
		uni.CodBDI = DefaultCodBDI
	}

	rev, err := s.qs.Revision(ctx)
	if err != nil {
		return nil, err
	}
	res := &Result{Revision: rev, Today: p.Today, Criteria: p.Criteria, OrderedBy: p.Order, NotEvaluated: []NotEvaluated{}, Rows: []Row{}, Notes: slices.Clone(Notes)}
	if res.Criteria == nil {
		res.Criteria = []Criterion{}
	}
	res.Columns = columns(p)
	if usesEvents(p) {
		res.Notes = append(res.Notes, EventNote)
	}

	offset := 0
	hash := paramsHash(p.Criteria, p.Order, uni)
	if p.Cursor != "" {
		var c screenCursor
		b, derr := base64.RawURLEncoding.DecodeString(p.Cursor)
		if derr != nil || json.Unmarshal(b, &c) != nil || c.Offset <= 0 || c.Hash != hash {
			return nil, query.ErrBadCursor
		}
		if c.Rev != rev || c.Today != p.Today.String() {
			return nil, query.ErrRevisionChanged
		}
		offset = c.Offset
	}

	members, err := s.universe(ctx, &uni)
	if err != nil {
		return nil, err
	}
	res.Universe = uni

	s.warm(ctx, rev, p.Today, members)
	needed := neededSignals(p)
	notEval := map[string]*NotEvaluated{}
	skip := func(reason, example string) {
		if ne := notEval[reason]; ne != nil {
			ne.Count++
			return
		}
		notEval[reason] = &NotEvaluated{Reason: reason, Count: 1, Example: example}
	}
	var rows []Row
	for _, in := range members {
		sr, err := s.signalsOf(ctx, rev, p.Today, in)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			skip("signals could not be computed", in.CodNeg+": "+err.Error())
			continue
		}
		vals := map[string]signals.Signal{}
		for _, sig := range sr.Signals {
			vals[sig.Name] = sig
		}
		missing := ""
		for _, n := range needed {
			if _, ok := vals[n]; !ok {
				missing = n
				break
			}
		}
		if missing != "" {
			why := "not computed"
			for _, u := range sr.Unavailable {
				if u.Name == missing {
					why = u.Reason
				}
			}
			skip(missing+" unavailable", in.CodNeg+": "+why)
			continue
		}
		ok := true
		for _, c := range p.Criteria {
			if !c.holds(vals[c.Signal].Value) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		row := Row{CodNeg: in.CodNeg, CodBDI: in.CodBDI, ISIN: in.CodIsi, Name: in.NomRes, Especi: in.Especi, AsOf: sr.AsOf, Signals: map[string]Value{}}
		for _, c := range res.Columns {
			if sig, ok := vals[c]; ok {
				row.Signals[c] = Value{Value: sig.Value, Unit: sig.Unit, Window: sig.Window}
			}
		}
		rows = append(rows, row)
	}

	for _, ne := range notEval {
		res.NotEvaluated = append(res.NotEvaluated, *ne)
	}
	sort.Slice(res.NotEvaluated, func(i, j int) bool { return res.NotEvaluated[i].Reason < res.NotEvaluated[j].Reason })

	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if o := p.Order; o != nil {
			va, vb := a.Signals[o.Signal].Value, b.Signals[o.Signal].Value
			if va != vb {
				if o.Direction == "desc" {
					return va > vb
				}
				return va < vb
			}
		}
		if a.CodNeg != b.CodNeg {
			return a.CodNeg < b.CodNeg
		}
		return a.CodBDI < b.CodBDI
	})
	res.Matched = len(rows)
	res.Summary = summarize(res)
	if offset > len(rows) {
		return nil, query.ErrBadCursor
	}
	rows = rows[offset:]
	if len(rows) > limit {
		rows = rows[:limit]
		b, _ := json.Marshal(screenCursor{Rev: rev, Today: p.Today.String(), Offset: offset + limit, Hash: hash})
		res.NextCursor = base64.RawURLEncoding.EncodeToString(b)
	}
	if rows != nil {
		res.Rows = rows
	}
	return res, nil
}

// summarize writes the sentence of Result.Summary from the counters.
func summarize(res *Result) string {
	u := res.Universe
	scope := "BDI " + u.CodBDI
	if u.CodBDI == "" {
		scope = "any BDI"
	}
	if n := len(u.Tickers); n > 0 {
		scope += fmt.Sprintf(", restricted to %d ticker(s) given by the caller", n)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Universe: %d instrument(s) (market %s, %s, last observation within %d weekday(s) of %s, the last trading day of the base)", u.Size, u.TpMerc, scope, u.MaxStaleDays, u.ReferenceDate)
	if u.ExcludedStale > 0 {
		fmt.Fprintf(&b, "; %d other(s) had stopped trading and were left out", u.ExcludedStale)
	}
	b.WriteString(". ")
	if len(u.UnknownTickers) > 0 {
		fmt.Fprintf(&b, "Not in the base: %s. ", strings.Join(u.UnknownTickers, ", "))
	}
	if len(res.Criteria) == 0 {
		fmt.Fprintf(&b, "No criteria were given: %d instrument(s) listed.", res.Matched)
	} else {
		fmt.Fprintf(&b, "%d satisfy the criteria.", res.Matched)
	}
	if len(res.NotEvaluated) == 0 {
		b.WriteString(" None was left unevaluated.")
		return b.String()
	}
	total := 0
	parts := make([]string, len(res.NotEvaluated))
	for i, ne := range res.NotEvaluated {
		total += ne.Count
		parts[i] = fmt.Sprintf("%s (%d)", ne.Reason, ne.Count)
	}
	fmt.Fprintf(&b, " %d could not be evaluated, which is neither a pass nor a fail: %s.", total, strings.Join(parts, "; "))
	return b.String()
}

// universe resolves the instruments to evaluate and fills the counters.
func (s *Service) universe(ctx context.Context, uni *Universe) ([]query.Instrument, error) {
	all, err := s.qs.Instruments(ctx, query.InstrumentFilter{TpMerc: uni.TpMerc})
	if err != nil {
		return nil, err
	}
	for _, in := range all {
		if in.LastDate.After(uni.ReferenceDate) {
			uni.ReferenceDate = in.LastDate
		}
	}
	seen := map[string]bool{}
	var out []query.Instrument
	for _, in := range all {
		if uni.CodBDI != "" && in.CodBDI != uni.CodBDI {
			continue
		}
		if len(uni.Tickers) > 0 {
			if !slices.Contains(uni.Tickers, in.CodNeg) {
				continue
			}
			seen[in.CodNeg] = true
		}
		if in.LastDate.IsZero() || civil.WeekdaysSince(in.LastDate, uni.ReferenceDate) > uni.MaxStaleDays {
			uni.ExcludedStale++
			continue
		}
		out = append(out, in)
	}
	for _, t := range uni.Tickers {
		if !seen[t] {
			uni.UnknownTickers = append(uni.UnknownTickers, t)
		}
	}
	uni.Size = len(out)
	return out, nil
}

// warm computes the signals of the universe with a few workers; the loop in
// Compute then reads them from memory, in order. Reads are independent and
// the base is in WAL mode, so they do not block each other.
func (s *Service) warm(ctx context.Context, rev int64, today civil.Date, members []query.Instrument) {
	workers := min(runtime.NumCPU(), maxWorkers, len(members))
	if workers < 2 {
		return
	}
	jobs := make(chan query.Instrument)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for in := range jobs {
				if ctx.Err() == nil {
					s.signalsOf(ctx, rev, today, in)
				}
			}
		}()
	}
	for _, in := range members {
		jobs <- in
	}
	close(jobs)
	wg.Wait()
}

// signalsOf computes, or recalls, the signals of one instrument.
func (s *Service) signalsOf(ctx context.Context, rev int64, today civil.Date, in query.Instrument) (*signals.Result, error) {
	key := cacheKey{rev, today}
	s.mu.Lock()
	if s.key != key || s.cache == nil {
		s.key, s.cache = key, map[int64]cached{}
	}
	if c, ok := s.cache[in.ID]; ok {
		s.mu.Unlock()
		return c.res, c.err
	}
	s.mu.Unlock()

	sr, err := s.sg.Compute(ctx, signals.Params{CodNeg: in.CodNeg, TpMerc: in.TpMerc, CodBDI: in.CodBDI, Today: today})
	if err != nil && ctx.Err() != nil {
		return nil, err // do not remember a cancellation
	}
	if err == nil && sr.Instrument.ID != in.ID {
		err = fmt.Errorf("ticker resolves to another series (id %d)", sr.Instrument.ID)
		sr = nil
	}
	s.mu.Lock()
	if s.key == key {
		s.cache[in.ID] = cached{sr, err}
	}
	s.computed++
	s.mu.Unlock()
	return sr, err
}

// columns lists the signals shown in rows: the caller's, then the context.
func columns(p Params) []string {
	var out []string
	add := func(n string) {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	for _, c := range p.Criteria {
		add(c.Signal)
	}
	if p.Order != nil {
		add(p.Order.Signal)
	}
	for _, n := range Context {
		add(n)
	}
	return out
}

// neededSignals are the ones an instrument must have to be evaluated.
func neededSignals(p Params) []string {
	var out []string
	for _, c := range p.Criteria {
		if !slices.Contains(out, c.Signal) {
			out = append(out, c.Signal)
		}
	}
	if p.Order != nil && !slices.Contains(out, p.Order.Signal) {
		out = append(out, p.Order.Signal)
	}
	return out
}

func usesEvents(p Params) bool {
	for _, n := range neededSignals(p) {
		if slices.Contains(eventSignals, n) {
			return true
		}
	}
	return false
}

func paramsHash(criteria []Criterion, order *Order, uni Universe) uint64 {
	h := fnv.New64a()
	for _, c := range criteria {
		fmt.Fprintf(h, "%s|", c)
	}
	if order != nil {
		fmt.Fprintf(h, "o=%s:%s|", order.Signal, order.Direction)
	}
	fmt.Fprintf(h, "u=%s|%s|%s|%d", uni.TpMerc, uni.CodBDI, strings.Join(uni.Tickers, ","), uni.MaxStaleDays)
	return h.Sum64()
}
