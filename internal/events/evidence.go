package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// Evidence of a detector proposal (PRD-F13 §3.3): what the prices, the money
// volume and the other events around a jump show about it. The names
// describe data, not merit; there is no order among them and none is a
// verdict. A proposal is never applied to a series because of its evidence:
// only a person's confirmation does that.
const (
	// EvidenceCashExplained: a confirmed cash distribution with the same ex
	// date accounts for the drop.
	EvidenceCashExplained = "cash_explained"
	// EvidenceCorroborated: integer ratio (1:n or n:1), the price level held
	// and the money volume stayed about the same.
	EvidenceCorroborated = "corroborated"
	// EvidenceCorroboratedBySibling: integer ratio and level held, and
	// another instrument of the same issuer has the same ratio on the same
	// ex date, corroborated on its own or already confirmed by a person.
	EvidenceCorroboratedBySibling = "corroborated_by_sibling"
	// EvidenceTypicalRatio: a typical ratio and the level held, without the
	// corroboration above.
	EvidenceTypicalRatio = "typical_ratio"
	// EvidenceLevelHeld: no typical ratio, but the price stayed at the new
	// level.
	EvidenceLevelHeld = "level_held"
	// EvidencePriceMove: the price did not stay at the new level.
	EvidencePriceMove = "price_move"
	// EvidenceMarketWide: many unrelated issuers jumped the same way on the
	// same day. A share event belongs to one issuer; a day like that is the
	// market (or the data of that day), whatever each ratio looks like.
	EvidenceMarketWide = "market_wide"
)

// The thresholds below were chosen on one base (quotes 2021–2026, 171
// proposals among liquid round-lot shares, measured on 15/11/2026; PRD-F13
// §2). They are named so that a second base can revisit them.
const (
	// TypicalTolerance is how far (relative) a jump may sit from a typical
	// ratio and still be labelled with it. 2% missed a real 10:1 reverse
	// split whose open/close ratio was 9.72 (PRD-F6); with 2%, 76 of the 171
	// had a typical ratio, with 4%, 100.
	TypicalTolerance = 0.04
	// levelTolerance bounds how far the price level of the sessions after
	// the jump may drift from the ratio (average close of levelWindow
	// sessions after ÷ before). Real splits drifted up to 12%.
	levelTolerance = 0.15
	levelWindow    = 5
	// Money volume after ÷ before, over up to volumeWindow sessions on each
	// side and at least volumeMinAfter after. In a split the quantity moves
	// by the factor and the money traded stays close; in a sell-off it
	// multiplies. Known splits measured between 0.48 and 1.23; a 31% market
	// drop measured 2.8. It reduces mistakes and does not end them: a real
	// crash can keep the volume in range.
	volumeWindow    = 10
	volumeMinAfter  = 5
	volumeStableMin = 0.4
	volumeStableMax = 2.5
	// cashTolerance bounds how far the drop may sit from what the cash
	// distributions of that ex date explain.
	cashTolerance = 0.10
	// levelMinRetention is the share of the jump (in log terms) the level
	// must keep. Without it, levelTolerance alone accepts a 30% spike that
	// is half gone in two sessions, because half of a small jump is within
	// 15% of the ratio.
	levelMinRetention = 0.5
	// marketWideIssuers is how many distinct issuers must jump the same way
	// on one ex date for the day to be read as market-wide. On the base
	// measured, an ordinary day has 0 to 3 jumps; the market fall of
	// 26/10/2026 has 95 issuers, and the next busiest days have 16 to 28.
	marketWideIssuers = 10
)

// CountsAsUnexplained reports whether an open proposal with this evidence is
// a jump the base cannot explain: the price changed level and no confirmed
// event accounts for it. Price moves that did not hold and drops explained
// by a cash distribution do not count.
func CountsAsUnexplained(evidence string) bool {
	switch evidence {
	case EvidenceCorroborated, EvidenceCorroboratedBySibling, EvidenceTypicalRatio, EvidenceLevelHeld:
		return true
	}
	return false // price_move, cash_explained, market_wide
}

// JumpNumbers are the measurements behind an evidence, kept with the
// proposal so that a reader sees why it was classified that way.
type JumpNumbers struct {
	Ratio          float64  `json:"ratio"`                      // open of the ex date ÷ previous close
	CloseRatio     float64  `json:"close_ratio"`                // close of the ex date ÷ previous close
	TypicalRatio   *float64 `json:"typical_ratio,omitempty"`    // the typical price ratio matched, if any
	Level          float64  `json:"level"`                      // average close after ÷ before
	Volume         *float64 `json:"money_volume,omitempty"`     // average money volume after ÷ before; absent with too few sessions
	SessionsAfter  int      `json:"sessions_after"`             // sessions from the ex date on, up to the window
	IssuersSameDay int      `json:"issuers_same_day,omitempty"` // distinct issuers with an open proposal the same way on this ex date
	CashShare      *float64 `json:"cash_share,omitempty"`       // confirmed cash distributions of that ex date ÷ previous close
}

// classification is what the pass (re)writes on an open detector proposal.
type classification struct {
	typ      string
	label    string
	num, den *int64
	evidence string
	numbers  JumpNumbers

	typical   float64 // matched typical price ratio (0 = none)
	integer   bool    // typical ratio of the 1:n / n:1 kind, n ≥ 2
	levelHeld bool
}

type jumpObs struct {
	open, close, volume float64
	fatcot              int64
}

// matchTypical returns the typical ratio closest to any of the candidate
// price ratios, within tol.
func matchTypical(candidates []float64, tol float64) (typical, bool) {
	best, found := math.Inf(1), typical{}
	ok := false
	for _, t := range typicals {
		for _, r := range candidates {
			if r <= 0 {
				continue
			}
			if d := math.Abs(r/t.ratio - 1); d <= tol && d < best {
				best, found, ok = d, t, true
			}
		}
	}
	return found, ok
}

func round(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(x*p) / p
}

func avgObs(xs []jumpObs, f func(jumpObs) float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var s float64
	for _, x := range xs {
		s += f(x)
	}
	return s / float64(len(xs))
}

// classifyJump measures one jump of an instrument at an ex date. ok is false
// when the observations around it no longer support a jump at all (the
// series changed, or the quotation factor differs across it).
func classifyJump(ctx context.Context, q store.Querier, instrumentID int64, isin string, ex civil.Date) (c classification, ok bool, err error) {
	load := func(query string) ([]jumpObs, error) {
		rows, err := q.QueryContext(ctx, query, instrumentID, ex.String(), volumeWindow)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []jumpObs
		for rows.Next() {
			var o jumpObs
			if err := rows.Scan(&o.open, &o.close, &o.volume, &o.fatcot); err != nil {
				return nil, err
			}
			out = append(out, o)
		}
		return out, rows.Err()
	}
	before, err := load(`SELECT preabe, preult, voltot, fatcot FROM observations WHERE instrument_id = ? AND trade_date < ? ORDER BY trade_date DESC LIMIT ?`)
	if err != nil {
		return c, false, err
	}
	after, err := load(`SELECT preabe, preult, voltot, fatcot FROM observations WHERE instrument_id = ? AND trade_date >= ? ORDER BY trade_date LIMIT ?`)
	if err != nil {
		return c, false, err
	}
	if len(before) == 0 || len(after) == 0 || before[0].close <= 0 || before[0].fatcot != after[0].fatcot {
		return c, false, nil
	}
	prev, first := before[0], after[0]
	ref := first.open
	if ref <= 0 {
		ref = first.close
	}
	if ref <= 0 {
		return c, false, nil
	}
	ratio := ref / prev.close
	n := JumpNumbers{Ratio: round(ratio, 4), SessionsAfter: len(after)}
	candidates := []float64{ratio}
	if first.close > 0 {
		n.CloseRatio = round(first.close/prev.close, 4)
		candidates = append(candidates, first.close/prev.close)
	}

	// Type, label and factor: the typical ratio when one matches; otherwise
	// only the direction is known.
	c.label = "livre"
	c.typ = TypeReverseSplit
	if ratio < 1 {
		c.typ = TypeSplit
	}
	reference := ratio
	if t, found := matchTypical(candidates, TypicalTolerance); found {
		num, den := t.num, t.den
		c.typ, c.label, c.num, c.den = t.typ, t.label, &num, &den
		c.typical, c.integer = t.ratio, t.ratio >= 2 || t.ratio <= 0.5
		reference = t.ratio
		tr := round(t.ratio, 4)
		n.TypicalRatio = &tr
	}

	// Level: did the price stay where the jump put it?
	na, nb := min(levelWindow, len(after)), min(levelWindow, len(before))
	level := avgObs(after[:na], func(o jumpObs) float64 { return o.close }) / avgObs(before[:nb], func(o jumpObs) float64 { return o.close })
	n.Level = round(level, 4)
	c.levelHeld = math.Abs(level/reference-1) <= levelTolerance &&
		level > 0 && math.Log(level)/math.Log(reference) >= levelMinRetention

	// Money volume: only with enough sessions after the jump.
	stable := false
	if len(after) >= volumeMinAfter {
		if vb := avgObs(before, func(o jumpObs) float64 { return o.volume }); vb > 0 {
			v := avgObs(after, func(o jumpObs) float64 { return o.volume }) / vb
			rv := round(v, 2)
			n.Volume = &rv
			stable = v >= volumeStableMin && v <= volumeStableMax
		}
	}

	// Cash distributions confirmed with this ex date, per unit, against the
	// previous close per unit (the close is quoted per lot of fatcot units).
	var cash sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT SUM(value) FROM events WHERE isin = ? AND status = 'confirmado' AND value IS NOT NULL AND ex_date = ?`, isin, ex.String()).Scan(&cash); err != nil {
		return c, false, err
	}
	cashExplains := false
	if cash.Valid && cash.Int64 > 0 && prev.fatcot > 0 {
		prevUnit := prev.close / 100 / float64(prev.fatcot)
		share := float64(cash.Int64) / 1e11 / prevUnit
		rs := round(share, 4)
		n.CashShare = &rs
		cashExplains = share < 1 && math.Abs((1-share)/ratio-1) <= cashTolerance
	}

	switch {
	case cashExplains:
		c.evidence = EvidenceCashExplained
	case !c.levelHeld:
		c.evidence = EvidencePriceMove
	case c.integer && stable:
		c.evidence = EvidenceCorroborated
	case c.typical != 0:
		c.evidence = EvidenceTypicalRatio // may become corroborated_by_sibling
	default:
		c.evidence = EvidenceLevelHeld
	}
	c.numbers = n
	return c, true, nil
}

// PassResult reports one pass of the detector.
type PassResult struct {
	Jumps        int            `json:"jumps"`            // jumps found by the scan of this pass
	New          int            `json:"new_proposals"`    // proposals created
	Reclassified int            `json:"reclassified"`     // open proposals whose type, factor, label or evidence changed
	Open         map[string]int `json:"open_by_evidence"` // open detector proposals, by evidence
	Unexplained  int            `json:"unexplained"`      // of those, the ones CountsAsUnexplained
	Revision     int64          `json:"revision"`
	Proposals    []Proposal     `json:"proposals"` // the jumps scanned, new or already covered
}

// Pass runs the detector over the base and brings every open detector
// proposal up to date (PRD-F13 §3.1, §3.2): it scans for jumps, records the
// new ones, and recomputes type, factor, label and evidence of all open
// proposals of source "detector", rewriting what changed with an audit
// record. Confirmed, rejected and cancelled events, and proposals of any
// other source, are never touched. It confirms nothing.
//
// It is meant to run after every load of quotes and after every write to
// events, once per command: the evidence depends on both.
func (s *Service) Pass(ctx context.Context, p DetectParams) (*PassResult, error) {
	props, err := s.Detect(ctx, p)
	if err != nil {
		return nil, err
	}
	res := &PassResult{Jumps: len(props), Open: map[string]int{}, Proposals: props}
	if res.Proposals == nil {
		res.Proposals = []Proposal{}
	}
	for _, pr := range props {
		if !pr.Existing {
			res.New++
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	type open struct {
		id        int64
		isin      string
		ex        civil.Date
		typ       string
		num, den  sql.NullInt64
		detail    map[string]any
		reason    string
		iid       int64
		cls       classification
		ok        bool
		marketDay bool // its ex date is a market-wide day
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, isin, COALESCE(ex_date,''), type, factor_num, factor_den, COALESCE(detail_json,''), COALESCE(reason,'')
		FROM events WHERE status = 'proposto' AND source = 'detector' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var all []*open
	for rows.Next() {
		o := &open{detail: map[string]any{}}
		var ex, detail string
		if err := rows.Scan(&o.id, &o.isin, &ex, &o.typ, &o.num, &o.den, &detail, &o.reason); err != nil {
			rows.Close()
			return nil, err
		}
		o.ex, _ = civil.Parse(ex)
		if detail != "" {
			_ = json.Unmarshal([]byte(detail), &o.detail)
		}
		if v, ok := o.detail["instrument_id"].(float64); ok {
			o.iid = int64(v)
		}
		all = append(all, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, o := range all {
		if o.iid == 0 || o.ex.IsZero() {
			continue
		}
		if o.cls, o.ok, err = classifyJump(ctx, tx, o.iid, o.isin, o.ex); err != nil {
			return nil, err
		}
	}

	// A day on which many unrelated issuers jumped the same way is the market,
	// not a set of corporate events, and on such a day price and volume
	// corroborate nothing: on 26/10/2026 eleven liquid shares opened at
	// exactly half the previous close with ordinary money volume, and would
	// have passed as 1:2 splits. What would be corroborated falls back to
	// typical_ratio (it warns, and is never confirmed in bulk); the rest is
	// market_wide. A drop a distribution explains keeps its evidence.
	type dayKey struct {
		ex   string
		down bool
	}
	sameDay := map[dayKey]map[string]bool{}
	for _, o := range all {
		if !o.ok {
			continue
		}
		k := dayKey{o.ex.String(), o.cls.numbers.Ratio < 1}
		if sameDay[k] == nil {
			sameDay[k] = map[string]bool{}
		}
		sameDay[k][issuerOf(o.isin)] = true
	}
	for _, o := range all {
		if !o.ok {
			continue
		}
		n := len(sameDay[dayKey{o.ex.String(), o.cls.numbers.Ratio < 1}])
		if n > 1 {
			o.cls.numbers.IssuersSameDay = n
		}
		if n < marketWideIssuers || o.cls.evidence == EvidenceCashExplained {
			continue
		}
		o.marketDay = true
		if o.cls.evidence == EvidenceCorroborated {
			o.cls.evidence = EvidenceTypicalRatio
		} else {
			o.cls.evidence = EvidenceMarketWide
		}
	}

	// Another class of the same issuer corroborates when it shows the same
	// typical ratio on the same ex date and either passed the volume test on
	// its own or was already confirmed by a person. Two classes falling
	// together are not independent evidence; a rejected one corroborates
	// nothing.
	type sibKey struct {
		issuer, ex string
		typical    float64
	}
	issuer := issuerOf
	corroborated := map[sibKey]map[string]bool{} // key -> ISINs that vouch
	vouch := func(k sibKey, isin string) {
		if k.issuer == "" {
			return
		}
		if corroborated[k] == nil {
			corroborated[k] = map[string]bool{}
		}
		corroborated[k][isin] = true
	}
	for _, o := range all {
		if o.ok && o.cls.evidence == EvidenceCorroborated {
			vouch(sibKey{issuer(o.isin), o.ex.String(), o.cls.typical}, o.isin)
		}
	}
	crows, err := tx.QueryContext(ctx, `SELECT isin, COALESCE(ex_date,''), factor_num, factor_den FROM events
		WHERE status = 'confirmado' AND type IN ('desdobramento', 'grupamento', 'bonificacao') AND factor_num > 0 AND factor_den > 0`)
	if err != nil {
		return nil, err
	}
	for crows.Next() {
		var isin, ex string
		var num, den int64
		if err := crows.Scan(&isin, &ex, &num, &den); err != nil {
			crows.Close()
			return nil, err
		}
		// A confirmed event multiplies the quantity by num/den, so the price
		// ratio it stands for is den/num.
		if t, found := matchTypical([]float64{float64(den) / float64(num)}, 1e-9); found {
			vouch(sibKey{issuer(isin), ex, t.ratio}, isin)
		}
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return nil, err
	}
	for _, o := range all {
		if !o.ok || o.marketDay || o.cls.evidence != EvidenceTypicalRatio || !o.cls.integer {
			continue
		}
		for isin := range corroborated[sibKey{issuer(o.isin), o.ex.String(), o.cls.typical}] {
			if isin != o.isin {
				o.cls.evidence = EvidenceCorroboratedBySibling
				break
			}
		}
	}

	// Rewrite what changed.
	type change struct {
		o     *open
		audit bool
	}
	var changes []change
	for _, o := range all {
		if !o.ok {
			res.Open["unclassified"]++
			continue
		}
		res.Open[o.cls.evidence]++
		if CountsAsUnexplained(o.cls.evidence) {
			res.Unexplained++
		}
		oldEvidence, _ := o.detail["evidence"].(string)
		oldLabel, _ := o.detail["label"].(string)
		sameFactor := o.num.Valid == (o.cls.num != nil) && o.den.Valid == (o.cls.den != nil) &&
			(o.cls.num == nil || (o.num.Int64 == *o.cls.num && o.den.Int64 == *o.cls.den))
		labelChanged := oldLabel != o.cls.label || o.typ != o.cls.typ || !sameFactor
		classChanged := labelChanged || oldEvidence != o.cls.evidence
		// A proposal classified for the first time is not a reclassification,
		// unless what the detector had recorded about it changed.
		audit := labelChanged || (oldEvidence != "" && oldEvidence != o.cls.evidence)
		nb, _ := json.Marshal(o.cls.numbers)
		ob, _ := json.Marshal(o.detail["numbers"])
		var nm, om any
		_ = json.Unmarshal(nb, &nm)
		_ = json.Unmarshal(ob, &om)
		nb2, _ := json.Marshal(nm)
		ob2, _ := json.Marshal(om)
		if classChanged || string(nb2) != string(ob2) {
			changes = append(changes, change{o, audit})
		}
	}

	if res.Revision, err = store.Revision(ctx, tx); err != nil {
		return nil, err
	}
	if res.New > 0 || len(changes) > 0 {
		if res.Revision, err = store.BumpRevision(ctx, tx); err != nil {
			return nil, err
		}
	}
	for _, ch := range changes {
		o := ch.o
		before := map[string]any{"type": o.typ, "label": o.detail["label"], "evidence": o.detail["evidence"]}
		if o.num.Valid && o.den.Valid {
			before["factor"] = fmt.Sprintf("%d/%d", o.num.Int64, o.den.Int64)
		}
		o.detail["label"] = o.cls.label
		o.detail["evidence"] = o.cls.evidence
		o.detail["numbers"] = o.cls.numbers
		o.detail["classified_revision"] = res.Revision
		db, _ := json.Marshal(o.detail)
		reason := fmt.Sprintf("detector: %s jump %.4f", o.cls.label, o.cls.numbers.Ratio)
		if _, err := tx.ExecContext(ctx, `UPDATE events SET type = ?, factor_num = ?, factor_den = ?, detail_json = ?, reason = ? WHERE id = ? AND status = 'proposto' AND source = 'detector'`,
			o.cls.typ, deref(o.cls.num), deref(o.cls.den), string(db), reason, o.id); err != nil {
			return nil, err
		}
		if !ch.audit {
			continue // only the measurements moved, as more sessions arrived
		}
		res.Reclassified++
		after := map[string]any{"type": o.cls.typ, "label": o.cls.label, "evidence": o.cls.evidence}
		if o.cls.num != nil && o.cls.den != nil {
			after["factor"] = fmt.Sprintf("%d/%d", *o.cls.num, *o.cls.den)
		}
		if err := logChange(ctx, tx, o.id, "reclassified", before, after, "detector pass", &res.Revision); err != nil {
			return nil, err
		}
	}
	return res, tx.Commit()
}

// issuerOf returns the issuer code of an ISIN (positions 3 to 6), which
// the classes of one company share.
func issuerOf(isin string) string {
	if len(isin) < 6 {
		return ""
	}
	return isin[2:6]
}
