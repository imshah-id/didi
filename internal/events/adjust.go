package events

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"

	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Adjustment modes.
const (
	ModeAll   = "all"   // stock events and cash distributions (market-standard "adjusted close")
	ModeStock = "stock" // only events that change the share count
)

// AdjustParams select an adjusted series (RF-16).
type AdjustParams struct {
	CodNeg string
	TpMerc string
	CodBDI string
	From   civil.Date
	To     civil.Date
	Mode   string // default ModeAll
	Strict bool   // any unadjustable stretch is an error
	Limit  int
	Cursor string
}

// AdjustedRow is one observation with its adjustment applied.
type AdjustedRow struct {
	query.Observation
	// Factor is the cumulative multiplier applied to the raw prices of this
	// row (10 decimals). Empty when the row could not be adjusted.
	Factor string `json:"factor,omitempty"`
	// Adjusted prices, 6 decimals; nil when unadjustable.
	AdjOpen     *string `json:"adj_open,omitempty"`
	AdjHigh     *string `json:"adj_high,omitempty"`
	AdjLow      *string `json:"adj_low,omitempty"`
	AdjAverage  *string `json:"adj_average,omitempty"`
	AdjClose    *string `json:"adj_close,omitempty"`
	AdjBid      *string `json:"adj_bid,omitempty"`
	AdjAsk      *string `json:"adj_ask,omitempty"`
	AdjQuantity *int64  `json:"adj_quantity,omitempty"` // units, scaled by the stock-event factor only
	Adjustable  bool    `json:"adjustable"`
}

// Gap is a stretch of dates that could not be adjusted and why.
type Gap struct {
	InstrumentID int64      `json:"instrument_id"`
	From         civil.Date `json:"from"`
	To           civil.Date `json:"to"`
	EventID      int64      `json:"event_id"`
	Reason       string     `json:"reason"`
}

// AdjustedPage is the answer to Adjusted.
type AdjustedPage struct {
	Revision     int64              `json:"revision"`
	Method       string             `json:"method"`
	Mode         string             `json:"mode"`
	Instruments  []query.Instrument `json:"instruments"`
	From         civil.Date         `json:"from"`
	To           civil.Date         `json:"to"`
	Items        []AdjustedRow      `json:"items"`
	NextCursor   string             `json:"next_cursor,omitempty"`
	EventsUsed   []Event            `json:"events_used"`
	Unadjustable []Gap              `json:"unadjustable"`
	Notes        []string           `json:"notes"`
}

// Method describes the computation, for the response header.
const Method = "Backward multiplicative factors applied to prices before each ex date: " +
	"cash f = (Pcom − D·fatcot)/Pcom with Pcom the instrument's own close on the com date; " +
	"split/bonus f = old/new quantity; reverse split f = old/new quantity. " +
	"Quantities are scaled by the inverse of the stock-event factors only; financial volume is unchanged."

// ErrUnadjustable is returned in strict mode when any stretch cannot be adjusted.
var ErrUnadjustable = errors.New("events: series has stretches that cannot be adjusted (strict mode)")

var adjustNotes = []string{
	"Adjusted prices are DERIVED values recomputed on demand from confirmed events; they change when events change (see 'revision' and 'events_used'). The raw series is in get_price_history.",
	"Only events with status 'confirmado' are applied; proposals are ignored. Cash distributions use the GROSS value; no tax, no reinvestment: this is not total return.",
	"Rows marked adjustable=false could not be adjusted (missing com-date price, different currency, or no event coverage) and carry no adjusted prices.",
	"Cash-event coverage from the CVM starts in October 2022; earlier stretches are adjusted only for events entered manually or confirmed from the detector.",
}

type adjCursor struct {
	Rev  int64  `json:"r"`
	Date string `json:"d"`
	IID  int64  `json:"i"`
}

// Adjusted computes the adjusted series for the instruments matching the
// filter.
func (s *Service) Adjusted(ctx context.Context, qs *query.Service, p AdjustParams) (*AdjustedPage, error) {
	if p.CodNeg == "" {
		return nil, errors.New("events: codneg is required")
	}
	if p.Mode == "" {
		p.Mode = ModeAll
	}
	if p.Mode != ModeAll && p.Mode != ModeStock {
		return nil, fmt.Errorf("events: mode must be %q or %q", ModeAll, ModeStock)
	}
	if !p.From.IsZero() && !p.To.IsZero() && p.To.Before(p.From) {
		return nil, fmt.Errorf("events: 'to' (%s) is before 'from' (%s)", p.To, p.From)
	}
	limit := p.Limit
	if limit <= 0 {
		limit = query.DefaultPageSize
	}
	if limit > query.MaxPageSize {
		limit = query.MaxPageSize
	}
	rev, err := store.Revision(ctx, s.db)
	if err != nil {
		return nil, err
	}
	var after *adjCursor
	if p.Cursor != "" {
		var c adjCursor
		b, derr := base64.RawURLEncoding.DecodeString(p.Cursor)
		if derr != nil || json.Unmarshal(b, &c) != nil || c.Date == "" {
			return nil, query.ErrBadCursor
		}
		if c.Rev != rev {
			return nil, query.ErrRevisionChanged
		}
		after = &c
	}

	// Whole raw history of every matching instrument (adjustment needs the
	// future events, so the window is applied after computing).
	full, err := qs.History(ctx, query.HistoryParams{
		InstrumentFilter: query.InstrumentFilter{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI},
		Limit:            query.MaxPageSize,
	})
	if err != nil {
		return nil, err
	}
	var all []query.Observation
	all = append(all, full.Items...)
	for full.NextCursor != "" {
		full, err = qs.History(ctx, query.HistoryParams{
			InstrumentFilter: query.InstrumentFilter{CodNeg: p.CodNeg, TpMerc: p.TpMerc, CodBDI: p.CodBDI},
			Limit:            query.MaxPageSize, Cursor: full.NextCursor,
		})
		if err != nil {
			return nil, err
		}
		all = append(all, full.Items...)
	}
	page := &AdjustedPage{Revision: rev, Method: Method, Mode: p.Mode, Instruments: full.Instruments, From: p.From, To: p.To,
		Items: []AdjustedRow{}, EventsUsed: []Event{}, Unadjustable: []Gap{}, Notes: adjustNotes}
	if len(all) == 0 {
		return page, nil
	}

	// Group by instrument and adjust each series independently.
	byInst := map[int64][]query.Observation{}
	var order []int64
	for _, o := range all {
		if _, ok := byInst[o.InstrumentID]; !ok {
			order = append(order, o.InstrumentID)
		}
		byInst[o.InstrumentID] = append(byInst[o.InstrumentID], o)
	}
	usedIDs := map[int64]bool{}
	var rowsOut []AdjustedRow
	for _, iid := range order {
		rows, used, gaps, err := s.adjustSeries(ctx, iid, byInst[iid], p.Mode)
		if err != nil {
			return nil, err
		}
		for _, e := range used {
			if !usedIDs[e.ID] {
				usedIDs[e.ID] = true
				page.EventsUsed = append(page.EventsUsed, e)
			}
		}
		page.Unadjustable = append(page.Unadjustable, gaps...)
		rowsOut = append(rowsOut, rows...)
	}
	if p.Strict && len(page.Unadjustable) > 0 {
		return page, ErrUnadjustable
	}

	// Window, order, cursor.
	var win []AdjustedRow
	for _, r := range rowsOut {
		if !p.From.IsZero() && r.TradeDate.Before(p.From) {
			continue
		}
		if !p.To.IsZero() && r.TradeDate.After(p.To) {
			continue
		}
		if after != nil && (r.TradeDate.String() < after.Date || (r.TradeDate.String() == after.Date && r.InstrumentID <= after.IID)) {
			continue
		}
		win = append(win, r)
	}
	sort.SliceStable(win, func(i, j int) bool {
		if win[i].TradeDate != win[j].TradeDate {
			return win[i].TradeDate.Before(win[j].TradeDate)
		}
		return win[i].InstrumentID < win[j].InstrumentID
	})
	if len(win) > limit {
		last := win[limit-1]
		win = win[:limit]
		b, _ := json.Marshal(adjCursor{Rev: rev, Date: last.TradeDate.String(), IID: last.InstrumentID})
		page.NextCursor = base64.RawURLEncoding.EncodeToString(b)
	}
	page.Items = win
	sort.Slice(page.EventsUsed, func(i, j int) bool { return page.EventsUsed[i].ExDate.Before(page.EventsUsed[j].ExDate) })
	return page, nil
}

// adjustSeries applies the confirmed events of one instrument's ISINs to
// its observations (oldest first).
func (s *Service) adjustSeries(ctx context.Context, iid int64, obs []query.Observation, mode string) ([]AdjustedRow, []Event, []Gap, error) {
	sort.Slice(obs, func(i, j int) bool { return obs[i].TradeDate.Before(obs[j].TradeDate) })
	isins := map[string]bool{}
	for _, o := range obs {
		isins[o.CodIsi] = true
	}
	var evs []Event
	for isin := range isins {
		rows, err := s.db.QueryContext(ctx, `SELECT `+eventCols+` FROM events e WHERE e.isin = ? AND e.status = 'confirmado' ORDER BY e.com_date`, isin)
		if err != nil {
			return nil, nil, nil, err
		}
		for rows.Next() {
			e, err := scanEvent(rows)
			if err != nil {
				rows.Close()
				return nil, nil, nil, err
			}
			evs = append(evs, e)
		}
		rows.Close()
	}
	first, last := obs[0].TradeDate, obs[len(obs)-1].TradeDate
	closeOn := map[civil.Date]query.Observation{}
	for _, o := range obs {
		closeOn[o.TradeDate] = o
	}

	// Resolve events into steps: one per stock event, and one per ex date
	// for cash events, because several distributions with the same ex date
	// form a single factor (Pcom − ΣD)/Pcom, as the market convention.
	type step struct {
		ex    civil.Date
		price *big.Rat // nil = unresolvable
		qty   *big.Rat
		evs   []Event
		why   string
		cashD *big.Rat // cash steps: Σ D in cents
		pcom  *big.Rat
	}
	var steps []*step
	cashSteps := map[civil.Date]*step{}
	for _, e := range evs {
		if mode == ModeStock && !IsStock(e.Type) {
			continue
		}
		ex := e.ExDate
		if ex.IsZero() {
			if e.ComDate.IsZero() {
				continue
			}
			var err error
			if ex, err = deriveExDate(ctx, s.db, e.ComDate); err != nil {
				return nil, nil, nil, err
			}
			if ex.IsZero() {
				continue // no session after com date yet: affects nothing
			}
		}
		if !ex.After(first) || ex.After(last) {
			continue // nothing before it, or after the series
		}
		if IsStock(e.Type) {
			st := &step{ex: ex, evs: []Event{e}}
			if num, den, ok := e.stockPriceFactor(); ok {
				st.price = big.NewRat(num, den) // old/new quantity
				st.qty = big.NewRat(den, num)   // new/old quantity
			} else {
				st.why = "stock event without factor"
			}
			steps = append(steps, st)
			continue
		}
		// Cash: accumulate into the step of this ex date.
		cs := cashSteps[ex]
		if cs == nil {
			cs = &step{ex: ex, qty: big.NewRat(1, 1), cashD: new(big.Rat)}
			cashSteps[ex] = cs
			steps = append(steps, cs)
		}
		cs.evs = append(cs.evs, e)
		if cs.why != "" {
			continue // already unresolvable
		}
		if e.Value == nil || *e.Value <= 0 {
			cs.why = "cash event without value"
			continue
		}
		com := e.ComDate
		if com.IsZero() {
			com = ex.AddDays(-1)
		}
		o, ok := closeOn[com]
		if !ok || o.Close <= 0 {
			cs.why = fmt.Sprintf("no observation of this instrument on com date %s", com)
			continue
		}
		if o.ModRef != e.Currency {
			cs.why = fmt.Sprintf("observation currency %s differs from event currency %s", o.ModRef, e.Currency)
			continue
		}
		// D per unit (scale 1e11) * fatcot, in cents: D_cents = value * fatcot / 1e9
		d := new(big.Rat).SetFrac(big.NewInt(*e.Value*o.FatCot), big.NewInt(1_000_000_000))
		cs.cashD.Add(cs.cashD, d)
		cs.pcom = new(big.Rat).SetInt64(int64(o.Close))
	}
	for _, cs := range cashSteps {
		if cs.why != "" {
			continue
		}
		if cs.cashD.Cmp(cs.pcom) >= 0 {
			cs.why = "distributions are not smaller than the com-date close"
			continue
		}
		cs.price = new(big.Rat).Quo(new(big.Rat).Sub(cs.pcom, cs.cashD), cs.pcom)
	}
	// Apply from the latest ex date backwards.
	sort.Slice(steps, func(i, j int) bool { return steps[i].ex.After(steps[j].ex) })

	var used []Event
	var gaps []Gap
	rows := make([]AdjustedRow, len(obs))
	price := big.NewRat(1, 1)
	qty := big.NewRat(1, 1)
	broken := false
	si := 0
	// Walk observations newest first so cumulative factors accumulate.
	for i := len(obs) - 1; i >= 0; i-- {
		o := obs[i]
		// Every event whose ex date is after this observation applies to it.
		for si < len(steps) && o.TradeDate.Before(steps[si].ex) {
			st := steps[si]
			if st.price == nil {
				broken = true
				gaps = append(gaps, Gap{InstrumentID: iid, From: first, To: st.ex.AddDays(-1), EventID: st.evs[0].ID, Reason: st.why})
			} else {
				price = new(big.Rat).Mul(price, st.price)
				qty = new(big.Rat).Mul(qty, st.qty)
				used = append(used, st.evs...)
			}
			si++
		}
		row := AdjustedRow{Observation: o}
		if !broken {
			row.Adjustable = true
			row.Factor = price.FloatString(10)
			row.AdjOpen = adj(o.Open, price)
			row.AdjHigh = adj(o.High, price)
			row.AdjLow = adj(o.Low, price)
			row.AdjAverage = adj(o.Average, price)
			row.AdjClose = adj(o.Close, price)
			row.AdjBid = adj(o.Bid, price)
			row.AdjAsk = adj(o.Ask, price)
			q := new(big.Rat).Mul(new(big.Rat).SetInt64(o.Quantity), qty)
			qi := new(big.Int).Quo(q.Num(), q.Denom()).Int64()
			row.AdjQuantity = &qi
		}
		rows[i] = row
	}
	return rows, used, gaps, nil
}

// adj multiplies a cents price by a factor and renders 6 decimals.
func adj(c dec.Cents, f *big.Rat) *string {
	v := new(big.Rat).Mul(new(big.Rat).SetFrac64(int64(c), 100), f)
	s := v.FloatString(6)
	return &s
}
