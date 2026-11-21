package events_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/ingest"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// leg is a run of sessions at one close and one traded quantity; the money
// volume of a session is close × quantity.
type leg struct {
	n     int
	close dec.Cents
	qty   int64
}

type series struct {
	ticker, isin, bdi string
	legs              []leg
}

// seed loads the series, all starting on the same weekday, and returns the
// trading days used.
func (e *env) seed(name string, ss ...series) []civil.Date {
	e.t.Helper()
	var days []civil.Date
	maxN := 0
	for _, s := range ss {
		n := 0
		for _, l := range s.legs {
			n += l.n
		}
		maxN = max(maxN, n)
	}
	for d := civil.Of(2024, 1, 2); len(days) < maxN; d = d.AddDays(1) {
		if !d.IsWeekend() {
			days = append(days, d)
		}
	}
	var qs []cotahist.Quote
	for _, s := range ss {
		i := 0
		for _, l := range s.legs {
			for k := 0; k < l.n; k++ {
				q := cotahisttest.Cash(s.ticker, days[i], l.close)
				q.PreAbe, q.QuaTot, q.VolTot = l.close, l.qty, l.close*dec.Cents(l.qty)
				if s.isin != "" {
					q.CodIsi = s.isin
				}
				if s.bdi != "" {
					q.CodBDI = s.bdi
				}
				qs = append(qs, q)
				i++
			}
		}
	}
	p := filepath.Join(e.dir, name)
	if err := os.WriteFile(p, cotahisttest.Build("COTAHIST.2024", civil.Of(2024, 12, 31), qs), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if _, err := ingest.New(e.db).ImportFile(e.ctx, p); err != nil {
		e.t.Fatal(err)
	}
	return days
}

func (e *env) pass() *events.PassResult {
	e.t.Helper()
	res, err := e.ev.Pass(e.ctx, events.DetectParams{})
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

// proposals returns the open detector proposals of an ISIN.
func (e *env) proposals(isin string) []events.Event {
	e.t.Helper()
	lr, err := e.ev.List(e.ctx, events.ListParams{ISIN: isin, Statuses: []string{events.StatusProposed}})
	if err != nil {
		e.t.Fatal(err)
	}
	return lr.Events
}

const petrON, petrPN = "BRPETRACNOR1", "BRPETRACNPR6"

// One jump, one series: what the prices and the money volume say about it
// (PRD-F13 §3.3).
func TestEvidenceOfOneJump(t *testing.T) {
	for _, c := range []struct {
		name     string
		legs     []leg
		evidence string
		label    string
		factor   string // "" = none
		counts   bool
	}{
		{"split 1:3, quantity tripled, money volume unchanged",
			[]leg{{30, 3000, 1000}, {30, 1000, 3000}}, events.EvidenceCorroborated, "1:3", "3/1", true},
		{"reverse split 10:1, money volume unchanged",
			[]leg{{30, 100, 50000}, {30, 1000, 5000}}, events.EvidenceCorroborated, "10:1", "1/10", true},
		{"50% drop that holds, with four times the money volume: a sell-off looks like 1:2",
			[]leg{{30, 2000, 1000}, {30, 1000, 8000}}, events.EvidenceTypicalRatio, "1:2", "2/1", true},
		{"bonus-like 33% drop with stable volume: not an integer ratio, never corroborated",
			[]leg{{30, 3000, 1000}, {30, 2000, 1500}}, events.EvidenceTypicalRatio, "+50%", "150/100", true},
		{"19:1 with the level held: no typical ratio, no factor",
			[]leg{{30, 100, 19000}, {30, 1900, 1000}}, events.EvidenceLevelHeld, "livre", "", true},
		{"40% rise that holds on eight times the volume: held, but nothing says it is an event",
			[]leg{{30, 1000, 1000}, {30, 1400, 5714}}, events.EvidenceLevelHeld, "livre", "", true},
		{"30% spike gone in two sessions",
			[]leg{{30, 1000, 1000}, {2, 1300, 1000}, {28, 1000, 1000}}, events.EvidencePriceMove, "livre", "", false},
		{"split 1:4 with seven sessions after: the volume test uses the seven",
			[]leg{{30, 4000, 1000}, {7, 1000, 4000}}, events.EvidenceCorroborated, "1:4", "4/1", true},
		{"split 1:4 with four sessions after: too few for the volume test",
			[]leg{{30, 4000, 1000}, {4, 1000, 4000}}, events.EvidenceTypicalRatio, "1:4", "4/1", true},
		{"split 1:4 on the last session of the base: proposed at once",
			[]leg{{30, 4000, 1000}, {1, 1000, 4000}}, events.EvidenceTypicalRatio, "1:4", "4/1", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.seed("q.txt", series{ticker: "PETR3", isin: petrON, legs: c.legs})
			res := e.pass()
			ps := e.proposals(petrON)
			// The spike case has two jumps (up and back); look at the first.
			if len(ps) == 0 {
				t.Fatalf("no proposal: %+v", *res)
			}
			p := ps[0]
			if p.Evidence != c.evidence {
				t.Errorf("evidence = %q, want %q (detail %s)", p.Evidence, c.evidence, p.Detail)
			}
			factor := ""
			if p.FactorNum != nil && p.FactorDen != nil {
				factor = itoa(*p.FactorNum) + "/" + itoa(*p.FactorDen)
			}
			if factor != c.factor {
				t.Errorf("factor = %q, want %q", factor, c.factor)
			}
			if events.CountsAsUnexplained(p.Evidence) != c.counts {
				t.Errorf("CountsAsUnexplained(%s) = %v", p.Evidence, !c.counts)
			}
			if res.Open[c.evidence] == 0 || (c.counts && res.Unexplained == 0) {
				t.Errorf("pass summary: %+v", *res)
			}
			// A second pass has nothing to do.
			again := e.pass()
			if again.New != 0 || again.Reclassified != 0 || again.Revision != res.Revision {
				t.Errorf("second pass: %+v (first revision %d)", *again, res.Revision)
			}
		})
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// A drop that a confirmed cash distribution of that ex date accounts for is
// not a share event. The evidence follows the events, not only the quotes:
// importing the distribution reclassifies the jump without a new load.
func TestCashDistributionExplainsTheDrop(t *testing.T) {
	e := newEnv(t)
	days := e.seed("q.txt", series{ticker: "PETR3", isin: petrON, legs: []leg{{30, 3000, 1000}, {30, 2000, 1000}}})
	if res := e.pass(); res.Open[events.EvidenceTypicalRatio] != 1 || res.Unexplained != 1 {
		t.Fatalf("before the distribution is known: %+v", *res)
	}
	// R$ 10.00 per share on a R$ 30.00 close, com date on the last session
	// before the drop: the ex date is the day of the jump.
	if _, err := e.ev.Add(e.ctx, events.NewEvent{ISIN: petrON, Type: events.TypeDividend, ComDate: days[29], Value: "10", Reason: "t"}); err != nil {
		t.Fatal(err)
	}
	res := e.pass()
	p := e.proposals(petrON)[0]
	if p.Evidence != events.EvidenceCashExplained || res.Reclassified != 1 || res.Unexplained != 0 {
		t.Errorf("after the distribution: evidence=%q pass=%+v", p.Evidence, *res)
	}
	var n int
	e.db.QueryRow(`SELECT COUNT(*) FROM event_changes WHERE event_id = ? AND action = 'reclassified'`, p.ID).Scan(&n)
	if n != 1 {
		t.Errorf("reclassification not in the audit trail: %d record(s)", n)
	}
}

// Another class of the issuer corroborates only when it stands on its own
// evidence or was confirmed by a person; two classes falling together do
// not vouch for each other, and a rejected one vouches for nothing.
func TestSiblingCorroboration(t *testing.T) {
	split := func(qtyAfter int64) []leg { return []leg{{30, 4000, 1000}, {30, 1000, qtyAfter}} }
	liquidON := series{ticker: "PETR3", isin: petrON, legs: split(4000)}    // money volume unchanged
	illiquidPN := series{ticker: "PETR4", isin: petrPN, legs: split(24000)} // six times the money volume

	t.Run("split in a liquid ON and an illiquid PN", func(t *testing.T) {
		e := newEnv(t)
		e.seed("q.txt", liquidON, illiquidPN)
		e.pass()
		on, pn := e.proposals(petrON)[0], e.proposals(petrPN)[0]
		if on.Evidence != events.EvidenceCorroborated || pn.Evidence != events.EvidenceCorroboratedBySibling {
			t.Fatalf("ON=%q PN=%q", on.Evidence, pn.Evidence)
		}
		// Confirming the ON alone does not take the PN's corroboration away.
		if _, err := e.ev.Confirm(e.ctx, on.ID, events.Change{Reason: "split approved"}); err != nil {
			t.Fatal(err)
		}
		if res := e.pass(); e.proposals(petrPN)[0].Evidence != events.EvidenceCorroboratedBySibling || res.Reclassified != 0 {
			t.Errorf("after confirming the ON: PN=%q pass=%+v", e.proposals(petrPN)[0].Evidence, *res)
		}
	})
	t.Run("the ON is rejected", func(t *testing.T) {
		e := newEnv(t)
		e.seed("q.txt", liquidON, illiquidPN)
		e.pass()
		if err := e.ev.Reject(e.ctx, e.proposals(petrON)[0].ID, "not an event"); err != nil {
			t.Fatal(err)
		}
		res := e.pass()
		if got := e.proposals(petrPN)[0].Evidence; got != events.EvidenceTypicalRatio {
			t.Errorf("PN after the ON was rejected = %q", got)
		}
		// And the rejected jump does not come back.
		if res.New != 0 || len(e.proposals(petrON)) != 0 {
			t.Errorf("rejected proposal came back: %+v", *res)
		}
	})
	t.Run("both classes fall 75% on heavy volume", func(t *testing.T) {
		e := newEnv(t)
		e.seed("q.txt", series{ticker: "PETR3", isin: petrON, legs: split(24000)}, illiquidPN)
		e.pass()
		if on, pn := e.proposals(petrON)[0].Evidence, e.proposals(petrPN)[0].Evidence; on != events.EvidenceTypicalRatio || pn != events.EvidenceTypicalRatio {
			t.Errorf("ON=%q PN=%q: neither should be corroborated", on, pn)
		}
	})
}

// The odd-lot series repeats the round lot with noisier prices: a jump that
// exists only there is not proposed.
func TestOddLotSeriesIsNotScannedWhenThereIsARoundLot(t *testing.T) {
	e := newEnv(t)
	e.seed("q.txt",
		series{ticker: "PETR3", isin: petrON, bdi: "02", legs: []leg{{60, 4000, 1000}}},
		series{ticker: "PETR3F", isin: petrON, bdi: "96", legs: []leg{{30, 4000, 10}, {30, 1000, 10}}})
	if res := e.pass(); res.Jumps != 0 || len(e.proposals(petrON)) != 0 {
		t.Errorf("odd-lot jump proposed: %+v", *res)
	}
	// With no round lot, the odd lot is all there is.
	e2 := newEnv(t)
	e2.seed("q.txt", series{ticker: "VALE3F", isin: "BRVALEACNOR0", bdi: "96", legs: []leg{{30, 4000, 10}, {30, 1000, 40}}})
	if res := e2.pass(); res.New != 1 {
		t.Errorf("odd-lot-only ISIN not scanned: %+v", *res)
	}
}

// A proposal recorded with the old 2% tolerance is rewritten by the pass
// with the current rule, and the trail keeps what it was (PRD-F13 §3.2).
func TestPassRelabelsOldProposals(t *testing.T) {
	e := newEnv(t)
	// 40.00 → 9.66 is 0.2415: 3.4% away from 1:4.
	e.seed("q.txt", series{ticker: "PETR3", isin: petrON, legs: []leg{{30, 4000, 1000}, {30, 966, 4000}}})
	old, err := e.ev.Detect(e.ctx, events.DetectParams{Tolerance: 0.02})
	if err != nil || len(old) != 1 || old[0].Label != "livre" || old[0].FactorNum != nil {
		t.Fatalf("with 2%%: %+v %v", old, err)
	}
	rev0, _ := e.qs.Revision(e.ctx)
	res := e.pass()
	p := e.proposals(petrON)[0]
	if res.Reclassified != 1 || res.New != 0 || res.Revision != rev0+1 {
		t.Errorf("pass: %+v (revision before %d)", *res, rev0)
	}
	if p.Type != events.TypeSplit || p.FactorNum == nil || *p.FactorNum != 4 || *p.FactorDen != 1 || p.Evidence != events.EvidenceCorroborated {
		t.Errorf("relabelled proposal: %+v", p)
	}
	var before, after string
	e.db.QueryRow(`SELECT before_json, after_json FROM event_changes WHERE event_id = ? AND action = 'reclassified'`, p.ID).Scan(&before, &after)
	if before == "" || after == "" {
		t.Errorf("no audit record: %q → %q", before, after)
	}
	// Confirmed and manual events are never rewritten.
	if _, err := e.ev.Confirm(e.ctx, p.ID, events.Change{Reason: "ok"}); err != nil {
		t.Fatal(err)
	}
	if again := e.pass(); again.Reclassified != 0 || again.New != 0 || len(again.Open) != 0 {
		t.Errorf("pass after confirmation: %+v", *again)
	}
}

// A day on which many unrelated issuers fall together is the market, not a
// set of corporate events, whatever ratio each fall resembles. And on such a
// day price and volume corroborate nothing: what looks like a split there
// warns, but is never confirmable in bulk.
func TestMarketWideDayIsNotASetOfEvents(t *testing.T) {
	e := newEnv(t)
	var ss []series
	for _, tk := range []string{"AAAA3", "BBBB3", "CCCC3", "DDDD3", "EEEE3", "FFFF3", "GGGG3", "HHHH3", "IIII3", "JJJJ3"} {
		// 33% down on five times the money volume, and it holds.
		ss = append(ss, series{ticker: tk, legs: []leg{{30, 3000, 1000}, {30, 2000, 7500}}})
	}
	// An eleventh issuer splits 1:4 that same day, money volume unchanged.
	ss = append(ss, series{ticker: "KKKK3", legs: []leg{{30, 4000, 1000}, {30, 1000, 4000}}})
	e.seed("q.txt", ss...)
	res := e.pass()
	if res.Open[events.EvidenceMarketWide] != 10 || res.Open[events.EvidenceCorroborated] != 0 || res.Open[events.EvidenceTypicalRatio] != 1 || res.Unexplained != 1 {
		t.Fatalf("pass: %+v", res.Open)
	}
	if events.CountsAsUnexplained(events.EvidenceMarketWide) {
		t.Error("a market-wide day must not count as an unexplained jump")
	}
	if p := e.proposals("BRKKKKACNOR1"); len(p) != 1 || p[0].Evidence != events.EvidenceTypicalRatio {
		t.Errorf("the split of that day: %+v", p)
	}
	// Nine issuers are not enough to call it the market.
	e2 := newEnv(t)
	e2.seed("q.txt", ss[:9]...)
	if res := e2.pass(); res.Open[events.EvidenceMarketWide] != 0 || res.Open[events.EvidenceTypicalRatio] != 9 {
		t.Errorf("nine issuers: %+v", res.Open)
	}
}
