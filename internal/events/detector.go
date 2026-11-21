package events

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// DetectParams tune the price-jump detector (RF-14).
type DetectParams struct {
	CodNeg string // empty = every cash-market instrument
	TpMerc string
	CodBDI string
	// Threshold is the minimum relative jump between a close and the next
	// open to be considered (default 0.25 = 25%).
	Threshold float64
	// Tolerance is how close (relative) the jump must be to a typical ratio
	// to be labelled with it (default TypicalTolerance).
	Tolerance float64
	// MinObs is the minimum number of observations BEFORE the ex date
	// (default 20). Nothing is required after it: a jump on the last
	// trading day of the base is proposed at once, and what it still lacks
	// shows in its evidence (PRD-F13 §3.1).
	MinObs int
}

// Proposal is a detected jump recorded as a "proposto" event.
type Proposal struct {
	EventID      int64      `json:"event_id"`
	InstrumentID int64      `json:"instrument_id"`
	CodNeg       string     `json:"codneg"`
	ISIN         string     `json:"isin"`
	ComDate      civil.Date `json:"com_date"`
	ExDate       civil.Date `json:"ex_date"`
	Close        dec.Cents  `json:"close_before"`
	NextOpen     dec.Cents  `json:"open_after"`
	Ratio        float64    `json:"ratio"` // open_after / close_before
	Type         string     `json:"type"`
	Label        string     `json:"label"` // "1:10", "+5%", "10:1" or "livre"
	FactorNum    *int64     `json:"factor_num,omitempty"`
	FactorDen    *int64     `json:"factor_den,omitempty"`
	Existing     bool       `json:"existing"` // an open proposal, a confirmed event or a rejected proposal already covers it
}

// typical ratios: price factor open_after/close_before -> type, label, qty factor num/den.
type typical struct {
	ratio    float64
	typ      string
	label    string
	num, den int64
}

var typicals = func() []typical {
	var t []typical
	for _, n := range []int64{2, 3, 4, 5, 8, 10, 20, 50, 100} {
		t = append(t, typical{1 / float64(n), TypeSplit, fmt.Sprintf("1:%d", n), n, 1})
		t = append(t, typical{float64(n), TypeReverseSplit, fmt.Sprintf("%d:1", n), 1, n})
	}
	for _, p := range []int64{5, 10, 20, 25, 50} {
		t = append(t, typical{100 / float64(100+p), TypeBonus, fmt.Sprintf("+%d%%", p), 100 + p, 100})
	}
	t = append(t, typical{3.0 / 4.0, TypeBonus, "+33%", 4, 3}) // 1/3 bonus
	return t
}()

// Detect scans consecutive observations for jumps and records proposals.
// Running it again never duplicates an open proposal.
func (s *Service) Detect(ctx context.Context, p DetectParams) ([]Proposal, error) {
	if p.Threshold <= 0 {
		p.Threshold = 0.25
	}
	if p.Tolerance <= 0 {
		p.Tolerance = TypicalTolerance
	}
	if p.MinObs <= 0 {
		p.MinObs = 20
	}
	where := "i.tpmerc = '010'"
	var args []any
	if p.CodNeg != "" {
		where += " AND i.codneg = ?"
		args = append(args, p.CodNeg)
	}
	if p.TpMerc != "" {
		where = "i.tpmerc = ?" + where[len("i.tpmerc = '010'"):]
		args = append([]any{p.TpMerc}, args...)
	}
	if p.CodBDI != "" {
		where += " AND i.codbdi = ?"
		args = append(args, p.CodBDI)
	}
	// One series per ISIN: the odd-lot series (BDI 96) repeats the round lot
	// with noisier prices, and is scanned only when the ISIN has no other.
	where += ` AND NOT (i.codbdi = '96' AND EXISTS (SELECT 1 FROM instruments j WHERE j.codisi = i.codisi AND j.tpmerc = i.tpmerc AND j.codbdi <> '96'))`
	rows, err := s.db.QueryContext(ctx, `SELECT i.id, i.codneg FROM instruments i WHERE `+where+` AND i.obs_count >= ? ORDER BY i.codneg`, append(args, p.MinObs+1)...)
	if err != nil {
		return nil, err
	}
	type inst struct {
		id     int64
		codneg string
	}
	var insts []inst
	for rows.Next() {
		var in inst
		if err := rows.Scan(&in.id, &in.codneg); err != nil {
			rows.Close()
			return nil, err
		}
		insts = append(insts, in)
	}
	rows.Close()

	var out []Proposal
	for _, in := range insts {
		props, err := s.detectInstrument(ctx, in.id, in.codneg, p)
		if err != nil {
			return out, err
		}
		out = append(out, props...)
	}
	return out, nil
}

type obsRow struct {
	date   civil.Date
	codisi string
	open   dec.Cents
	close  dec.Cents
	fatcot int64
}

func (s *Service) detectInstrument(ctx context.Context, id int64, codneg string, p DetectParams) ([]Proposal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT trade_date, codisi, preabe, preult, fatcot FROM observations WHERE instrument_id = ? ORDER BY trade_date`, id)
	if err != nil {
		return nil, err
	}
	var obs []obsRow
	for rows.Next() {
		var o obsRow
		var d string
		if err := rows.Scan(&d, &o.codisi, &o.open, &o.close, &o.fatcot); err != nil {
			rows.Close()
			return nil, err
		}
		o.date, _ = civil.Parse(d)
		obs = append(obs, o)
	}
	rows.Close()

	var out []Proposal
	for i := 1; i < len(obs); i++ {
		prev, cur := obs[i-1], obs[i]
		if i < p.MinObs {
			continue
		}
		if prev.close <= 0 || prev.fatcot != cur.fatcot {
			continue // a change of quotation factor is not a corporate event
		}
		ref := cur.open
		if ref <= 0 {
			ref = cur.close
		}
		if ref <= 0 {
			continue
		}
		ratio := float64(ref) / float64(prev.close)
		if math.Abs(ratio-1) < p.Threshold {
			continue
		}
		prop := Proposal{InstrumentID: id, CodNeg: codneg, ISIN: cur.codisi, ComDate: prev.date, ExDate: cur.date,
			Close: prev.close, NextOpen: ref, Ratio: ratio, Label: "livre"}
		if ratio < 1 {
			prop.Type = TypeSplit
		} else {
			prop.Type = TypeReverseSplit
		}
		// Match against typical ratios using both the next open and the next
		// close relative to the previous close: whichever lands closer.
		best := math.Inf(1)
		candidates := []float64{ratio}
		if cur.close > 0 {
			candidates = append(candidates, float64(cur.close)/float64(prev.close))
		}
		for _, t := range typicals {
			for _, r := range candidates {
				if d := math.Abs(r/t.ratio - 1); d <= p.Tolerance && d < best {
					best = d
					num, den := t.num, t.den
					prop.Type, prop.Label, prop.FactorNum, prop.FactorDen = t.typ, t.label, &num, &den
				}
			}
		}
		if err := s.recordProposal(ctx, &prop); err != nil {
			return out, err
		}
		out = append(out, prop)
	}
	return out, nil
}

// recordProposal inserts the proposal unless a share event of the same ISIN
// and ex date already exists as an open proposal, a confirmed event or a
// REJECTED proposal: a person's "this is not an event" is final, and the
// detector does not bring the jump back (PRD-F13 §3.1).
func (s *Service) recordProposal(ctx context.Context, prop *Proposal) error {
	var existing int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM events WHERE isin = ? AND ex_date = ? AND status IN ('proposto', 'confirmado', 'rejeitado') AND type IN ('desdobramento', 'grupamento', 'bonificacao') LIMIT 1`,
		prop.ISIN, prop.ExDate.String()).Scan(&existing)
	if err == nil {
		prop.EventID, prop.Existing = existing, true
		return nil
	}
	evidence := map[string]any{
		"codneg": prop.CodNeg, "instrument_id": prop.InstrumentID, "close_before": prop.Close.String(),
		"open_after": prop.NextOpen.String(), "ratio": prop.Ratio, "label": prop.Label,
	}
	eb, _ := json.Marshal(evidence)
	out, err := s.db.ExecContext(ctx, `INSERT INTO events(isin, type, com_date, ex_date, ex_date_derived, currency, factor_num, factor_den, status, source, detail_json, reason, created_at)
		VALUES (?, ?, ?, ?, 0, 'R$', ?, ?, 'proposto', 'detector', ?, ?, ?)`,
		prop.ISIN, prop.Type, prop.ComDate.String(), prop.ExDate.String(), deref(prop.FactorNum), deref(prop.FactorDen), string(eb),
		fmt.Sprintf("detector: %s jump %.4f", prop.Label, prop.Ratio), store.Now())
	if err != nil {
		return err
	}
	prop.EventID, _ = out.LastInsertId()
	return logChange(ctx, s.db, prop.EventID, "created", nil, evidence, "detector", nil)
}
