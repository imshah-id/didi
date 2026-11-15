package screen_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/screen"
	"github.com/phbpx/didi/internal/signals"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// The base: 30 weekdays from 2024-01-02, every close at 10.00.
//
//	AAAA3  round lot, dividend 0.40 → yield 4%
//	BBBB3  round lot, dividend 0.70 → yield 7%
//	CCCC3  round lot, dividend 0.90 → yield 9%
//	DDDD3  round lot, no events
//	EEEE3  round lot, stopped trading after 5 days (stale)
//	GGGG3  round lot, only the last 10 days (short series), no events
//	FFFF3F fractional (BDI 96)
//	HHHH1  subscription right (BDI 10)
type env struct {
	svc  *screen.Service
	last civil.Date
	ctx  context.Context
}

func setup(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	var days []civil.Date
	for d := civil.Of(2024, 1, 2); len(days) < 30; d = d.AddDays(1) {
		if !d.IsWeekend() {
			days = append(days, d)
		}
	}
	var qs []cotahist.Quote
	series := func(ticker, bdi string, from, to int) {
		for _, d := range days[from:to] {
			q := cotahisttest.Cash(ticker, d, dec.Cents(1000))
			q.CodBDI = bdi
			qs = append(qs, q)
		}
	}
	for _, tk := range []string{"AAAA3", "BBBB3", "CCCC3", "DDDD3"} {
		series(tk, "02", 0, 30)
	}
	series("EEEE3", "02", 0, 5)
	series("GGGG3", "02", 20, 30)
	series("FFFF3F", "96", 0, 30)
	series("HHHH1", "10", 0, 30)
	p := filepath.Join(dir, "q.txt")
	os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644)
	ctx := context.Background()
	if _, err := ingest.New(db).ImportFile(ctx, p); err != nil {
		t.Fatal(err)
	}
	q, ev := query.New(db), events.New(db)
	for tk, v := range map[string]string{"AAAA": "0.4", "BBBB": "0.7", "CCCC": "0.9"} {
		if _, err := ev.Add(ctx, events.NewEvent{ISIN: "BR" + tk + "ACNOR1", Type: events.TypeDividend, ComDate: days[10], Value: v, Reason: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	return &env{svc: screen.New(q, signals.New(q, ev)), last: days[29], ctx: ctx}
}

func (e *env) run(t *testing.T, p screen.Params) *screen.Result {
	t.Helper()
	p.Today = e.last.AddDays(1)
	res, err := e.svc.Compute(e.ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func tickers(res *screen.Result) string {
	var out []string
	for _, r := range res.Rows {
		out = append(out, r.CodNeg)
	}
	return strings.Join(out, ",")
}

func crit(t *testing.T, texts ...string) []screen.Criterion {
	t.Helper()
	var out []screen.Criterion
	for _, s := range texts {
		c, err := screen.ParseCriterion(s)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func notEvaluated(res *screen.Result, reason string) *screen.NotEvaluated {
	for i := range res.NotEvaluated {
		if res.NotEvaluated[i].Reason == reason {
			return &res.NotEvaluated[i]
		}
	}
	return nil
}

func TestCriterionSplitsMatchedFailedAndNotEvaluated(t *testing.T) {
	e := setup(t)
	res := e.run(t, screen.Params{Criteria: crit(t, "trailing_yield_12m>=0.06")})

	// Default universe: round lot, traded recently. The fractional series,
	// the subscription right and the stale ticker are not in it.
	u := res.Universe
	if u.TpMerc != "010" || u.CodBDI != "02" || u.Size != 5 || u.ExcludedStale != 1 || u.ReferenceDate != e.last || u.MaxStaleDays != 5 {
		t.Errorf("universe: %+v", u)
	}
	// 7% and 9% match, alphabetically; 4% fails and is in neither list.
	if got := tickers(res); got != "BBBB3,CCCC3" || res.Matched != 2 {
		t.Errorf("rows: %s matched=%d", got, res.Matched)
	}
	if res.OrderedBy != nil {
		t.Errorf("no order was asked for, got %+v", res.OrderedBy)
	}
	// One sentence says what was looked at, what passed and what could not
	// be evaluated; it is what an assistant is told to repeat.
	for _, want := range []string{"Universe: 5 instrument(s)", "BDI 02", "within 5 weekday(s) of " + e.last.String(), "1 other(s) had stopped trading",
		"2 satisfy the criteria", "2 could not be evaluated", "trailing_yield_12m unavailable (2)"} {
		if !strings.Contains(res.Summary, want) {
			t.Errorf("summary lacks %q: %s", want, res.Summary)
		}
	}
	// Absence is not zero: the two tickers without events are counted apart.
	ne := notEvaluated(res, "trailing_yield_12m unavailable")
	if ne == nil || ne.Count != 2 || !strings.Contains(ne.Example, "no confirmed cash distributions") {
		t.Errorf("not_evaluated: %+v", res.NotEvaluated)
	}
	// The caller's signal comes first, then the fixed context.
	if want := []string{"trailing_yield_12m", "last_close", "median_volume_21d", "distributions_count_12m"}; !reflect.DeepEqual(res.Columns, want) {
		t.Errorf("columns: %v", res.Columns)
	}
	b := res.Rows[0]
	if b.ISIN != "BRBBBBACNOR1" || b.AsOf != e.last || b.Signals["distributions_count_12m"].Value != 1 || b.Signals["last_close"].Value != 10 {
		t.Errorf("row: %+v", b)
	}
	if v := b.Signals["trailing_yield_12m"]; v.Value < 0.0699 || v.Value > 0.0701 || v.Unit != "ratio" || v.Window == "" {
		t.Errorf("yield cell: %+v", v)
	}
	// Median financial volume: 500,000 units × R$ 10.00 every day.
	if v := b.Signals["median_volume_21d"]; v.Value != 5_000_000 || v.Unit != "brl" {
		t.Errorf("volume cell: %+v", v)
	}
	if !slicesContain(res.Notes, "import-csv") {
		t.Errorf("a screen on yield must carry the event note: %v", res.Notes)
	}
}

func slicesContain(notes []string, sub string) bool {
	for _, n := range notes {
		if strings.Contains(n, sub) {
			return true
		}
	}
	return false
}

func TestOrderIsOneSignalAndExplicit(t *testing.T) {
	e := setup(t)
	o, err := screen.ParseOrder("trailing_yield_12m:desc")
	if err != nil {
		t.Fatal(err)
	}
	res := e.run(t, screen.Params{Order: o})
	if got := tickers(res); got != "CCCC3,BBBB3,AAAA3" {
		t.Errorf("desc: %s", got)
	}
	if res.OrderedBy == nil || res.OrderedBy.Signal != "trailing_yield_12m" || res.OrderedBy.Direction != "desc" {
		t.Errorf("ordered_by: %+v", res.OrderedBy)
	}
	// Instruments without the ordering signal cannot be placed: counted.
	if ne := notEvaluated(res, "trailing_yield_12m unavailable"); ne == nil || ne.Count != 2 {
		t.Errorf("not_evaluated: %+v", res.NotEvaluated)
	}
	o.Direction = "asc"
	if got := tickers(e.run(t, screen.Params{Order: o})); got != "AAAA3,BBBB3,CCCC3" {
		t.Errorf("asc: %s", got)
	}
	// No criteria and no order: the whole universe, alphabetical, no event note.
	all := e.run(t, screen.Params{})
	if got := tickers(all); got != "AAAA3,BBBB3,CCCC3,DDDD3,GGGG3" || len(all.NotEvaluated) != 0 {
		t.Errorf("plain: %s %+v", got, all.NotEvaluated)
	}
	if !strings.Contains(all.Summary, "No criteria were given: 5 instrument(s) listed. None was left unevaluated.") {
		t.Errorf("plain summary: %s", all.Summary)
	}
	if slicesContain(all.Notes, "import-csv") {
		t.Error("event note without an event signal in the criteria")
	}
}

func TestRule2ARejectsCombinations(t *testing.T) {
	for _, bad := range []string{
		"return_21d+return_63d>0",        // expression between signals
		"trailing_yield_12m>=0.05 or 1",  // disjunction
		"trailing_yield_12m>=return_21d", // signal against signal
		"trailing_yield_12m!=0",          // operator not accepted
		"last_distribution>1",            // structured signal
		"quality>1",                      // not a signal
		"trailing_yield_12m",             // no operator
	} {
		if _, err := screen.ParseCriterion(bad); err == nil {
			t.Errorf("criterion %q accepted", bad)
		}
	}
	for _, bad := range []string{"trailing_yield_12m,return_21d:desc", "trailing_yield_12m", "trailing_yield_12m:best", "upcoming_payments:desc"} {
		if _, err := screen.ParseOrder(bad); err == nil {
			t.Errorf("order %q accepted", bad)
		}
	}
	_, err := screen.ParseOrder("trailing_yield_12m,return_21d:desc")
	if err == nil || !strings.Contains(err.Error(), screen.Rule) {
		t.Errorf("the error should quote the rule: %v", err)
	}
	if o, err := screen.ParseOrder(""); o != nil || err != nil {
		t.Errorf("empty order: %v %v", o, err)
	}
	e := setup(t)
	if _, err := e.svc.Compute(e.ctx, screen.Params{Criteria: []screen.Criterion{{Signal: "score", Op: ">", Value: 1}}}); err == nil {
		t.Error("Compute must validate too")
	}
}

func TestStaleAndShortSeries(t *testing.T) {
	e := setup(t)
	// The ticker that stopped trading comes back when the caller widens the window.
	wide := 40
	res := e.run(t, screen.Params{MaxStaleDays: &wide})
	if got := tickers(res); !strings.Contains(got, "EEEE3") || res.Universe.ExcludedStale != 0 || res.Universe.Size != 6 {
		t.Errorf("wide: %s %+v", got, res.Universe)
	}
	// A 10-observation series has no 21-observation return: not evaluated,
	// with the reason of the window.
	res = e.run(t, screen.Params{Criteria: crit(t, "return_21d>=-1")})
	ne := notEvaluated(res, "return_21d unavailable")
	if ne == nil || ne.Count != 1 || !strings.HasPrefix(ne.Example, "GGGG3: needs 21") {
		t.Errorf("short series: %+v", res.NotEvaluated)
	}
	if got := tickers(res); got != "AAAA3,BBBB3,CCCC3,DDDD3" {
		t.Errorf("rows: %s", got)
	}
}

func TestExplicitTickersIgnoreTheDefaultBDI(t *testing.T) {
	e := setup(t)
	res := e.run(t, screen.Params{Tickers: []string{"ffff3f", "AAAA3", "ZZZZ9"}})
	if got := tickers(res); got != "AAAA3,FFFF3F" {
		t.Errorf("rows: %s", got)
	}
	u := res.Universe
	if !strings.Contains(res.Summary, "any BDI, restricted to 3 ticker(s) given by the caller") || !strings.Contains(res.Summary, "Not in the base: ZZZZ9.") {
		t.Errorf("summary with tickers: %s", res.Summary)
	}
	if u.CodBDI != "" || !reflect.DeepEqual(u.UnknownTickers, []string{"ZZZZ9"}) || res.Rows[1].CodBDI != "96" {
		t.Errorf("universe: %+v rows: %+v", u, res.Rows)
	}
	// An explicit BDI still narrows.
	res = e.run(t, screen.Params{CodBDI: "10"})
	if got := tickers(res); got != "HHHH1" {
		t.Errorf("bdi 10: %s", got)
	}
}

func TestSameRevisionIsAnsweredFromMemory(t *testing.T) {
	e := setup(t)
	p := screen.Params{Criteria: crit(t, "trailing_yield_12m>=0.06")}
	first := e.run(t, p)
	n := e.svc.Computations()
	if n != 5 {
		t.Errorf("computations after the first screen: %d", n)
	}
	second := e.run(t, p)
	if !reflect.DeepEqual(first, second) {
		t.Error("same screen, same revision: different answers")
	}
	// Other criteria on the same revision and day reuse the signals too.
	e.run(t, screen.Params{Criteria: crit(t, "last_close>=1", "median_volume_21d>=1")})
	if got := e.svc.Computations(); got != n {
		t.Errorf("recomputed: %d → %d", n, got)
	}
}

func TestPaging(t *testing.T) {
	e := setup(t)
	p1 := e.run(t, screen.Params{Limit: 2})
	if tickers(p1) != "AAAA3,BBBB3" || p1.NextCursor == "" || p1.Matched != 5 {
		t.Fatalf("page 1: %s cursor=%q matched=%d", tickers(p1), p1.NextCursor, p1.Matched)
	}
	p2 := e.run(t, screen.Params{Limit: 2, Cursor: p1.NextCursor})
	p3 := e.run(t, screen.Params{Limit: 2, Cursor: p2.NextCursor})
	if tickers(p2) != "CCCC3,DDDD3" || tickers(p3) != "GGGG3" || p3.NextCursor != "" {
		t.Errorf("pages: %s | %s (%q)", tickers(p2), tickers(p3), p3.NextCursor)
	}
	// A cursor belongs to its criteria and to its day.
	_, err := e.svc.Compute(e.ctx, screen.Params{Limit: 2, Cursor: p1.NextCursor, Criteria: crit(t, "last_close>=1"), Today: e.last.AddDays(1)})
	if !errors.Is(err, query.ErrBadCursor) {
		t.Errorf("cursor reused with other criteria: %v", err)
	}
	_, err = e.svc.Compute(e.ctx, screen.Params{Limit: 2, Cursor: p1.NextCursor, Today: e.last.AddDays(2)})
	if !errors.Is(err, query.ErrRevisionChanged) {
		t.Errorf("cursor reused on another day: %v", err)
	}
	if _, err := e.svc.Compute(e.ctx, screen.Params{Cursor: "garbage"}); !errors.Is(err, query.ErrBadCursor) {
		t.Errorf("garbage cursor: %v", err)
	}
}

// Rule 2-A item 5: nothing the screen exposes uses the vocabulary of merit.
func TestVocabulary(t *testing.T) {
	names := append([]string{}, screen.Context...)
	names = append(names, signals.Scalar...)
	for _, typ := range []reflect.Type{reflect.TypeOf(screen.Result{}), reflect.TypeOf(screen.Row{}), reflect.TypeOf(screen.Universe{}), reflect.TypeOf(screen.NotEvaluated{}), reflect.TypeOf(screen.Criterion{}), reflect.TypeOf(screen.Order{})} {
		for i := 0; i < typ.NumField(); i++ {
			names = append(names, strings.Split(typ.Field(i).Tag.Get("json"), ",")[0])
		}
	}
	for _, n := range names {
		if err := signals.CheckName(n); err != nil {
			t.Error(err)
		}
	}
}
