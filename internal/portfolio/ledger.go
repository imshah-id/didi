package portfolio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Flow is money entering or leaving the portfolio (what separates TWR from MWR).
type Flow struct {
	Date       civil.Date `json:"date"`
	Kind       string     `json:"kind"` // aporte | retirada
	Amount     dec.Cents  `json:"amount"`
	Implicit   bool       `json:"implicit"`          // recorded by Didi to cover a purchase without balance
	InKind     bool       `json:"in_kind,omitempty"` // custody transfer valued at its recorded cost, not cash
	MovementID *int64     `json:"movement_id,omitempty"`
	EventID    *int64     `json:"event_id,omitempty"`
	Reason     string     `json:"reason,omitempty"` // cash-mode 'none': which movement or event the flow stands for
}

// PendingFraction is the non-whole remainder of a stock event, until the
// person records the auction proceeds (venda_fracao).
type PendingFraction struct {
	EventID  int64      `json:"event_id"`
	ExDate   civil.Date `json:"ex_date"`
	Quantity string     `json:"quantity"` // decimal text, e.g. "0.5"
	Cost     dec.Cents  `json:"cost"`     // share of the position's cost carried by the fraction
}

// Position is one ISIN held on the reference date.
type Position struct {
	ISIN            string            `json:"isin"`
	CodNeg          string            `json:"codneg"`
	Quantity        int64             `json:"quantity"`
	Cost            dec.Cents         `json:"cost"`
	AveragePrice    string            `json:"average_price"` // cost ÷ quantity, 4 decimals; the portfolio's average, not necessarily the tax one
	FeesInformed    bool              `json:"fees_informed"` // false when any buy/sell of this ISIN came without fees
	Fractions       []PendingFraction `json:"pending_fractions,omitempty"`
	LastClose       *dec.Cents        `json:"last_close,omitempty"`
	LastCloseDate   civil.Date        `json:"last_close_date"`
	StaleDays       int               `json:"stale_days"` // weekdays between the last close and the reference date
	MarketValue     *dec.Cents        `json:"market_value,omitempty"`
	Unrealized      *dec.Cents        `json:"unrealized,omitempty"`
	Realized        dec.Cents         `json:"realized"`
	IncomeEstimated dec.Cents         `json:"income_estimated"`
	IncomeRecorded  dec.Cents         `json:"income_recorded"`
	EventsApplied   []int64           `json:"events_applied"`
}

// ClosedPosition is an ISIN no longer held, kept for its realized result.
type ClosedPosition struct {
	ISIN            string    `json:"isin"`
	CodNeg          string    `json:"codneg"`
	Realized        dec.Cents `json:"realized"`
	IncomeEstimated dec.Cents `json:"income_estimated"`
	IncomeRecorded  dec.Cents `json:"income_recorded"`
}

// PositionsParams select a portfolio and a reference date (default: last
// observation in the base).
type PositionsParams struct {
	Portfolio string
	At        civil.Date
}

// PositionsResult answers Positions.
type PositionsResult struct {
	Revision             int64            `json:"revision"`
	Portfolio            Portfolio        `json:"portfolio"`
	At                   civil.Date       `json:"at"`
	Positions            []Position       `json:"positions"`
	Closed               []ClosedPosition `json:"closed,omitempty"`
	Cash                 dec.Cents        `json:"cash"`
	TotalCost            dec.Cents        `json:"total_cost"`
	TotalMarketValue     dec.Cents        `json:"total_market_value"`
	TotalValue           dec.Cents        `json:"total_value"` // market value + cash
	TotalUnrealized      dec.Cents        `json:"total_unrealized"`
	TotalRealized        dec.Cents        `json:"total_realized"`
	TotalIncomeEstimated dec.Cents        `json:"total_income_estimated"`
	TotalIncomeRecorded  dec.Cents        `json:"total_income_recorded"`
	Deposits             dec.Cents        `json:"deposits"`    // cash: explicit + implicit
	Withdrawals          dec.Cents        `json:"withdrawals"` // cash: explicit
	ImplicitDeposits     dec.Cents        `json:"implicit_deposits"`
	TransfersIn          dec.Cents        `json:"transfers_in"`  // in kind, at recorded cost
	TransfersOut         dec.Cents        `json:"transfers_out"` // in kind, at the cost written off
	Flows                []Flow           `json:"flows"`
	EventsApplied        []int64          `json:"events_applied"`
	Warnings             []string         `json:"warnings"`
	Notes                []string         `json:"notes"`
}

// Entry is one line of the statement: a movement, an applied event, an
// income credit or a cash flow, with the running cash balance.
type Entry struct {
	Date          civil.Date `json:"date"`
	Kind          string     `json:"kind"` // movement | event | income | flow
	Type          string     `json:"type"`
	MovementID    *int64     `json:"movement_id,omitempty"`
	EventID       *int64     `json:"event_id,omitempty"`
	ISIN          string     `json:"isin,omitempty"`
	CodNeg        string     `json:"codneg,omitempty"`
	QuantityDelta int64      `json:"quantity_delta"`
	CashDelta     dec.Cents  `json:"cash_delta"`
	CashAfter     dec.Cents  `json:"cash_after"`
	Implicit      bool       `json:"implicit,omitempty"`
	Estimated     bool       `json:"estimated,omitempty"`
	Description   string     `json:"description"`
}

// StatementParams select a portfolio and a date range.
type StatementParams struct {
	Portfolio string
	From, To  civil.Date
}

// StatementResult answers Statement.
type StatementResult struct {
	Revision  int64      `json:"revision"`
	Portfolio Portfolio  `json:"portfolio"`
	From      civil.Date `json:"from"`
	To        civil.Date `json:"to"`
	Entries   []Entry    `json:"entries"`
	Flows     []Flow     `json:"flows"`
	Cash      dec.Cents  `json:"cash"`
	Warnings  []string   `json:"warnings"`
	Notes     []string   `json:"notes"`
}

// --- replay ---------------------------------------------------------------

type posState struct {
	isin, codneg              string
	qty, cost                 int64 // cents
	realized, incEst, incRec  int64
	feesInformed, feesMissing bool
	fractions                 []PendingFraction
	events                    []int64
	comQty                    map[int64]int64 // cash event id -> quantity held at the com date close
}

type ledger struct {
	cash     int64
	pos      map[string]*posState
	order    []string
	flows    []Flow
	entries  []Entry
	income   []IncomeItem
	sales    []SaleItem
	warnings []string
	applied  []int64
	generic  int // estimates of the generic CVM type provento_dinheiro
}

// finish adds the warnings that depend on the whole replay.
func (l *ledger) finish() {
	if l.generic > 0 {
		l.warnings = append(l.warnings, fmt.Sprintf("%d income estimate(s) come from events of the generic type 'provento_dinheiro' (the CVM filing did not say dividend or JCP) and were credited GROSS; if they were JCP, the amount received was 15%%–17.5%% lower", l.generic))
	}
}

// book is everything the replay needs, loaded once: the sorted items (movements,
// stock events, income credits and com-date snapshots) and the dates of
// recorded income that supersede estimates.
type book struct {
	items      []item
	superseded map[int64]int64 // cash event id -> id of the provento_recebido that stands for it (PRD-F11 §3.5)
	warnings   []string
	isins      []string
	first      civil.Date // first active movement
}

// incomeMatchDays is how far (calendar days) a recorded income may sit from
// the credit date of the estimate it replaces: the real credit lands a
// session or two after the announced date, while monthly payers are 30 days
// apart.
const incomeMatchDays = 7

// matchRecorded pairs each recorded income (provento_recebido) with the
// estimate it stands for: same ISIN, credit dates at most incomeMatchDays
// apart, preferring the pair whose amounts are closest (a payer often
// credits several tranches on one date, so the date alone cannot tell them
// apart), then the closest dates. One movement supersedes at most one
// estimate and vice versa; what is left on either side counts.
func matchRecorded(movements []Movement, estimates []IncomeItem) map[int64]int64 {
	type pair struct {
		ev, mv int64
		diff   int64
		gap    int
	}
	var pairs []pair
	for _, e := range estimates {
		if !e.Estimated || e.EventID == nil {
			continue
		}
		for j := range movements {
			m := &movements[j]
			if m.Type != TypeIncomeReceived || m.ISIN != e.ISIN || m.Value == nil {
				continue
			}
			gap := daysApart(m.TradeDate, e.Date)
			if gap > incomeMatchDays {
				continue
			}
			diff := int64(*m.Value) - int64(e.Net)
			if diff < 0 {
				diff = -diff
			}
			pairs = append(pairs, pair{ev: *e.EventID, mv: m.ID, diff: diff, gap: gap})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		a, b := pairs[i], pairs[j]
		if a.diff != b.diff {
			return a.diff < b.diff
		}
		if a.gap != b.gap {
			return a.gap < b.gap
		}
		if a.ev != b.ev {
			return a.ev < b.ev
		}
		return a.mv < b.mv
	})
	out := map[int64]int64{}
	used := map[int64]bool{}
	for _, p := range pairs {
		if _, done := out[p.ev]; done || used[p.mv] {
			continue
		}
		out[p.ev] = p.mv
		used[p.mv] = true
	}
	return out
}

// daysApart is the absolute distance in calendar days.
func daysApart(a, b civil.Date) int {
	d := int(a.Time().Sub(b.Time()).Hours() / 24)
	if d < 0 {
		d = -d
	}
	return d
}

type stockEv struct {
	id       int64
	isin     string
	typ      string
	exDate   civil.Date
	num, den int64
	unit     *big.Rat // bonus unit value in R$, when declared
}

type cashEv struct {
	id        int64
	isin      string
	typ       string
	comDate   civil.Date
	credit    civil.Date
	creditSrc string // payment | ex
	value     int64  // per unit, scaled 1e11
}

type item struct {
	date  civil.Date
	phase int // 0 stock event (start of day), 1 income credit, 2 movements, 3 com-date snapshot (end of day)
	seq   int64
	mv    *Movement
	ev    *stockEv
	cash  *cashEv
	snap  *cashEv
}

func (l *ledger) state(isin, codneg string) *posState {
	p := l.pos[isin]
	if p == nil {
		p = &posState{isin: isin, codneg: codneg, comQty: map[int64]int64{}}
		l.pos[isin] = p
		l.order = append(l.order, isin)
	}
	if p.codneg == "" {
		p.codneg = codneg
	}
	return p
}

func (l *ledger) add(e Entry) {
	e.CashAfter = dec.Cents(l.cash)
	l.entries = append(l.entries, e)
}

// debit takes amount from cash, recording an implicit deposit first when
// the balance is short (ADR-0002 D2).
func (l *ledger) debit(amount int64, on civil.Date) {
	if short := amount - l.cash; short > 0 {
		l.cash += short
		l.flows = append(l.flows, Flow{Date: on, Kind: TypeDeposit, Amount: dec.Cents(short), Implicit: true})
		l.add(Entry{Date: on, Kind: "flow", Type: TypeDeposit, CashDelta: dec.Cents(short), Implicit: true,
			Description: fmt.Sprintf("aporte implícito de %s para cobrir compra sem saldo", dec.Cents(short))})
	}
	l.cash -= amount
}

// replay rebuilds the book of a portfolio up to and including upTo.
func replay(ctx context.Context, q store.Querier, pid int64, upTo civil.Date) (*ledger, error) {
	bk, err := loadBook(ctx, q, pid, upTo)
	if err != nil {
		return nil, err
	}
	l := newLedger(bk)
	for _, it := range bk.items {
		if err := l.apply(it, bk.superseded); err != nil {
			return nil, err
		}
	}
	l.finish()
	return l, nil
}

func newLedger(bk *book) *ledger {
	return &ledger{pos: map[string]*posState{}, warnings: append([]string{}, bk.warnings...)}
}

// loadBook loads the active movements up to upTo, the confirmed events of
// their ISINs, and sorts everything in application order: per date, stock
// events (start of day), income credits, movements, com-date snapshots.
func loadBook(ctx context.Context, q store.Querier, pid int64, upTo civil.Date) (*book, error) {
	bk := &book{superseded: map[int64]int64{}}
	rows, err := q.QueryContext(ctx, `SELECT `+movementCols+` FROM movements m WHERE m.portfolio_id = ? AND m.status = 'ativo' AND m.trade_date <= ? ORDER BY m.trade_date, m.id`, pid, upTo.String())
	if err != nil {
		return nil, err
	}
	var movements []Movement
	for rows.Next() {
		m, err := scanMovement(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		movements = append(movements, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(movements) == 0 {
		return bk, nil
	}
	bk.first = movements[0].TradeDate

	isinSet := map[string]bool{}
	for i := range movements {
		m := &movements[i]
		if m.ISIN != "" {
			isinSet[m.ISIN] = true
		}
		bk.items = append(bk.items, item{date: m.TradeDate, phase: 2, seq: m.ID, mv: m})
	}
	for is := range isinSet {
		bk.isins = append(bk.isins, is)
	}
	sort.Strings(bk.isins)
	stock, cashEvs, warnings, err := loadEvents(ctx, q, isinSet)
	if err != nil {
		return nil, err
	}
	bk.warnings = warnings
	for i := range stock {
		if !stock[i].exDate.After(upTo) {
			bk.items = append(bk.items, item{date: stock[i].exDate, phase: 0, seq: stock[i].id, ev: &stock[i]})
		}
	}
	for i := range cashEvs {
		c := &cashEvs[i]
		bk.items = append(bk.items, item{date: c.comDate, phase: 3, seq: c.id, snap: c})
		if !c.credit.After(upTo) {
			bk.items = append(bk.items, item{date: c.credit, phase: 1, seq: c.id, cash: c})
		}
	}
	sort.SliceStable(bk.items, func(i, j int) bool {
		a, b := bk.items[i], bk.items[j]
		if a.date != b.date {
			return a.date.Before(b.date)
		}
		if a.phase != b.phase {
			return a.phase < b.phase
		}
		return a.seq < b.seq
	})
	// Recorded incomes replace estimates: the amounts of the estimates depend
	// on the positions at the com dates, so a dry replay computes them first.
	hasRecorded := false
	for i := range movements {
		if movements[i].Type == TypeIncomeReceived {
			hasRecorded = true
			break
		}
	}
	if hasRecorded {
		pre := newLedger(bk)
		for _, it := range bk.items {
			if err := pre.apply(it, nil); err != nil {
				return nil, err
			}
		}
		bk.superseded = matchRecorded(movements, pre.income)
	}
	return bk, nil
}

// apply plays one item on the ledger.
func (l *ledger) apply(it item, superseded map[int64]int64) error {
	switch {
	case it.ev != nil:
		l.applyStock(it.ev)
	case it.snap != nil:
		if p := l.pos[it.snap.isin]; p != nil {
			p.comQty[it.snap.id] = p.qty
		}
	case it.cash != nil:
		l.applyIncome(it.cash, superseded)
	case it.mv != nil:
		return l.applyMovement(it.mv)
	}
	return nil
}

// marketValue values the positions with the given closes (cents, with the
// quotation factor) and returns the total and the total cost.
func (l *ledger) marketValue(closes map[string]closeInfo) (mv, cost int64) {
	for _, isin := range l.order {
		p := l.pos[isin]
		cost += p.cost
		if p.qty <= 0 {
			continue
		}
		if c, ok := closes[isin]; ok {
			mv += roundDivBig(new(big.Int).Mul(big.NewInt(p.qty), big.NewInt(c.close)), big.NewInt(c.fatcot))
		}
	}
	return mv, cost
}

type closeInfo struct {
	close, fatcot int64
	on            civil.Date
}

func loadEvents(ctx context.Context, q store.Querier, isins map[string]bool) ([]stockEv, []cashEv, []string, error) {
	if len(isins) == 0 {
		return nil, nil, nil, nil
	}
	var list []string
	for is := range isins {
		list = append(list, is)
	}
	sort.Strings(list)
	args := make([]any, len(list))
	for i, is := range list {
		args[i] = is
	}
	rows, err := q.QueryContext(ctx, `SELECT id, isin, type, COALESCE(com_date,''), COALESCE(ex_date,''), COALESCE(payment_date,''), value, factor_num, factor_den, COALESCE(detail_json,'')
		FROM events WHERE status = 'confirmado' AND isin IN (`+strings.TrimSuffix(strings.Repeat("?,", len(list)), ",")+`) ORDER BY id`, args...)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	var stock []stockEv
	var cash []cashEv
	var warnings []string
	for rows.Next() {
		var id int64
		var isin, typ, com, ex, pay, detail string
		var value, num, den sql.NullInt64
		if err := rows.Scan(&id, &isin, &typ, &com, &ex, &pay, &value, &num, &den, &detail); err != nil {
			return nil, nil, nil, err
		}
		switch {
		case events.IsStock(typ):
			exd, _ := civil.Parse(ex)
			if exd.IsZero() || !num.Valid || !den.Valid || num.Int64 <= 0 || den.Int64 <= 0 {
				warnings = append(warnings, fmt.Sprintf("event #%d (%s %s) has no ex date or factor and was not applied", id, typ, isin))
				continue
			}
			ev := stockEv{id: id, isin: isin, typ: typ, exDate: exd, num: num.Int64, den: den.Int64}
			if typ == events.TypeBonus {
				ev.unit = bonusUnitValue(detail)
				if ev.unit == nil {
					warnings = append(warnings, fmt.Sprintf("bonus event #%d (%s, ex %s) declares no unit value: cost unchanged (conservative); record a transferencia_entrada with the attributed cost to correct", id, isin, exd))
				}
			}
			stock = append(stock, ev)
		case events.IsCash(typ):
			comd, _ := civil.Parse(com)
			payd, _ := civil.Parse(pay)
			exd, _ := civil.Parse(ex)
			if comd.IsZero() || !value.Valid || value.Int64 <= 0 {
				continue
			}
			c := cashEv{id: id, isin: isin, typ: typ, comDate: comd, value: value.Int64, credit: payd, creditSrc: "payment"}
			if c.credit.IsZero() {
				c.credit, c.creditSrc = exd, "ex"
			}
			if c.credit.IsZero() {
				warnings = append(warnings, fmt.Sprintf("cash event #%d (%s %s com %s) has neither payment nor ex date and was not credited", id, typ, isin, comd))
				continue
			}
			cash = append(cash, c)
		}
	}
	return stock, cash, warnings, rows.Err()
}

// bonusUnitValue looks for a declared unit value in the event detail.
func bonusUnitValue(detail string) *big.Rat {
	if detail == "" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(detail), &m) != nil {
		return nil
	}
	for _, k := range []string{"unit_value", "valor_unitario", "bonus_value", "value"} {
		switch v := m[k].(type) {
		case string:
			if r, ok := new(big.Rat).SetString(strings.ReplaceAll(strings.TrimSpace(v), ",", ".")); ok && r.Sign() > 0 {
				return r
			}
		case float64:
			if v > 0 {
				return new(big.Rat).SetFloat64(v)
			}
		}
	}
	return nil
}

func (l *ledger) applyStock(ev *stockEv) {
	p := l.pos[ev.isin]
	if p == nil || p.qty <= 0 {
		return
	}
	oldQty := p.qty
	newRat := new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(oldQty), big.NewInt(ev.num)), big.NewInt(ev.den))
	newQty := new(big.Int).Quo(newRat.Num(), newRat.Denom()).Int64() // floor (positive)
	frac := new(big.Rat).Sub(newRat, new(big.Rat).SetInt64(newQty))
	if ev.typ == events.TypeBonus && ev.unit != nil {
		added := new(big.Rat).Sub(newRat, new(big.Rat).SetInt64(oldQty))
		p.cost += ratToCents(new(big.Rat).Mul(added, ev.unit))
	}
	if frac.Sign() > 0 {
		share := new(big.Rat).Mul(new(big.Rat).SetInt64(p.cost), new(big.Rat).Quo(frac, newRat)) // already in cents
		fracCost := roundDivBig(share.Num(), share.Denom())
		p.cost -= fracCost
		p.fractions = append(p.fractions, PendingFraction{EventID: ev.id, ExDate: ev.exDate, Quantity: strings.TrimRight(strings.TrimRight(frac.FloatString(6), "0"), "."), Cost: dec.Cents(fracCost)})
	}
	p.qty = newQty
	p.events = append(p.events, ev.id)
	l.applied = append(l.applied, ev.id)
	desc := fmt.Sprintf("%s %d/%d: %d → %d", ev.typ, ev.num, ev.den, oldQty, newQty)
	if frac.Sign() > 0 {
		desc += fmt.Sprintf(" + fração %s pendente", strings.TrimRight(strings.TrimRight(frac.FloatString(6), "0"), "."))
	}
	id := ev.id
	l.add(Entry{Date: ev.exDate, Kind: "event", Type: ev.typ, EventID: &id, ISIN: ev.isin, CodNeg: p.codneg, QuantityDelta: newQty - oldQty, Description: desc})
}

// jcpWithholdingBP returns the IRRF rate on JCP, in basis points, in force
// on the payment date (ADR-0002 D2: dated table, not a tax assessment).
func jcpWithholdingBP(on civil.Date) int64 {
	if on.Before(civil.Of(2026, 1, 1)) {
		return 1500 // 15% to 2025-12-31
	}
	return 1750 // 17.5% from 2026-01-01 (LC 224/2025)
}

func (l *ledger) applyIncome(c *cashEv, superseded map[int64]int64) {
	p := l.pos[c.isin]
	if p == nil {
		return
	}
	qty := p.comQty[c.id]
	if qty <= 0 {
		return
	}
	// gross cents = qty × value / 1e9 (value is per unit at 1e11)
	grossBig := new(big.Int).Mul(big.NewInt(qty), big.NewInt(c.value))
	gross := roundDivBig(grossBig, big.NewInt(1_000_000_000))
	amount := gross
	desc := fmt.Sprintf("%s estimado: %d × %s (bruto)", c.typ, qty, events.FormatValue(c.value))
	if c.typ == events.TypeJCP {
		bp := jcpWithholdingBP(c.credit)
		amount = roundDivBig(new(big.Int).Mul(big.NewInt(amount), big.NewInt(10000-bp)), big.NewInt(10000))
		desc = fmt.Sprintf("jcp estimado: %d × %s, líquido de IRRF %s%%", qty, events.FormatValue(c.value), strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.2f", float64(bp)/100), "0"), "."))
	}
	if c.creditSrc == "ex" {
		desc += " (creditado na data ex: evento sem data de pagamento)"
	}
	if amount <= 0 {
		return
	}
	id := c.id
	it := IncomeItem{Date: c.credit, ISIN: c.isin, CodNeg: p.codneg, Type: c.typ, EventID: &id, Quantity: qty, ComDate: c.comDate,
		UnitValue: events.FormatValue(c.value), Gross: dec.Cents(gross), Withholding: dec.Cents(gross - amount), Net: dec.Cents(amount), Estimated: true, CreditedOn: c.creditSrc, Description: desc}
	if mid, ok := superseded[c.id]; ok {
		// The person recorded what actually arrived: keep the estimate
		// visible, but neither credited nor counted.
		it.Superseded = true
		it.SupersededBy = &mid
		it.Description += fmt.Sprintf(" — substituído pelo provento registrado #%d", mid)
		l.income = append(l.income, it)
		return
	}
	l.cash += amount
	p.incEst += amount
	l.income = append(l.income, it)
	if c.typ == events.TypeCash {
		l.generic++
	}
	l.add(Entry{Date: c.credit, Kind: "income", Type: c.typ, EventID: &id, ISIN: c.isin, CodNeg: p.codneg, CashDelta: dec.Cents(amount), Estimated: true, Description: desc})
}

func (l *ledger) applyMovement(m *Movement) error {
	id := m.ID
	switch m.Type {
	case TypeBuy, TypeSubscription:
		p := l.state(m.ISIN, m.CodNeg)
		gross := *m.Quantity*int64(*m.Price) + int64(m.Fees)
		l.debit(gross, m.TradeDate)
		p.qty += *m.Quantity
		p.cost += gross
		l.noteFees(p, m)
		l.add(Entry{Date: m.TradeDate, Kind: "movement", Type: m.Type, MovementID: &id, ISIN: m.ISIN, CodNeg: p.codneg, QuantityDelta: *m.Quantity, CashDelta: dec.Cents(-gross),
			Description: fmt.Sprintf("%s %d × %s + custos %s", m.Type, *m.Quantity, *m.Price, m.Fees)})
	case TypeSell, TypeTransferOut:
		p := l.pos[m.ISIN]
		if p == nil || p.qty < *m.Quantity {
			have := int64(0)
			if p != nil {
				have = p.qty
			}
			return fmt.Errorf("portfolio: %s of %d %s on %s exceeds the position (%d) — movement #%d", m.Type, *m.Quantity, m.ISIN, m.TradeDate, have, m.ID)
		}
		costOut := roundDivBig(new(big.Int).Mul(big.NewInt(p.cost), big.NewInt(*m.Quantity)), big.NewInt(p.qty))
		p.cost -= costOut
		p.qty -= *m.Quantity
		if m.Type == TypeSell {
			proceeds := *m.Quantity*int64(*m.Price) - int64(m.Fees)
			p.realized += proceeds - costOut
			l.cash += proceeds
			l.noteFees(p, m)
			price := *m.Price
			l.sales = append(l.sales, SaleItem{Date: m.TradeDate, ISIN: m.ISIN, CodNeg: p.codneg, Type: TypeSell, MovementID: id, Quantity: *m.Quantity, Price: &price,
				Gross: dec.Cents(*m.Quantity * int64(*m.Price)), Fees: m.Fees, Net: dec.Cents(proceeds), Cost: dec.Cents(costOut), Result: dec.Cents(proceeds - costOut), FeesInformed: m.Fees > 0, Account: m.Account})
			l.add(Entry{Date: m.TradeDate, Kind: "movement", Type: m.Type, MovementID: &id, ISIN: m.ISIN, CodNeg: p.codneg, QuantityDelta: -*m.Quantity, CashDelta: dec.Cents(proceeds),
				Description: fmt.Sprintf("venda %d × %s − custos %s; custo baixado %s; resultado %s", *m.Quantity, *m.Price, m.Fees, dec.Cents(costOut), dec.Cents(proceeds-costOut))})
		} else {
			// An in-kind withdrawal: declared as a flow at the cost written
			// off, so performance does not read it as a loss.
			l.flows = append(l.flows, Flow{Date: m.TradeDate, Kind: TypeWithdrawal, Amount: dec.Cents(costOut), InKind: true, MovementID: &id})
			l.add(Entry{Date: m.TradeDate, Kind: "movement", Type: m.Type, MovementID: &id, ISIN: m.ISIN, CodNeg: p.codneg, QuantityDelta: -*m.Quantity,
				Description: fmt.Sprintf("transferência de saída %d; custo baixado %s (fluxo em espécie)", *m.Quantity, dec.Cents(costOut))})
		}
	case TypeTransferIn:
		p := l.state(m.ISIN, m.CodNeg)
		p.qty += *m.Quantity
		p.cost += int64(*m.Value)
		if *m.Value > 0 {
			l.flows = append(l.flows, Flow{Date: m.TradeDate, Kind: TypeDeposit, Amount: *m.Value, InKind: true, MovementID: &id})
		}
		l.add(Entry{Date: m.TradeDate, Kind: "movement", Type: m.Type, MovementID: &id, ISIN: m.ISIN, CodNeg: p.codneg, QuantityDelta: *m.Quantity,
			Description: fmt.Sprintf("transferência de entrada %d ao custo %s (fluxo em espécie)", *m.Quantity, *m.Value)})
	case TypeFractionSale:
		p := l.pos[m.ISIN]
		idx := -1
		if p != nil {
			for i, f := range p.fractions {
				if m.EventID != nil && f.EventID == *m.EventID {
					idx = i
				}
			}
		}
		if idx < 0 {
			return fmt.Errorf("portfolio: no pending fraction of %s from event #%v on %s — movement #%d", m.ISIN, deref(m.EventID), m.TradeDate, m.ID)
		}
		f := p.fractions[idx]
		p.fractions = append(p.fractions[:idx:idx], p.fractions[idx+1:]...)
		p.realized += int64(*m.Value) - int64(f.Cost)
		l.cash += int64(*m.Value)
		l.sales = append(l.sales, SaleItem{Date: m.TradeDate, ISIN: m.ISIN, CodNeg: p.codneg, Type: TypeFractionSale, MovementID: id, EventID: m.EventID, FractionQty: f.Quantity,
			Gross: *m.Value, Net: *m.Value, Cost: f.Cost, Result: *m.Value - f.Cost, FeesInformed: true, Account: m.Account})
		l.add(Entry{Date: m.TradeDate, Kind: "movement", Type: m.Type, MovementID: &id, EventID: m.EventID, ISIN: m.ISIN, CodNeg: p.codneg, CashDelta: *m.Value,
			Description: fmt.Sprintf("venda de fração %s (evento #%d) por %s; custo %s", f.Quantity, f.EventID, *m.Value, f.Cost)})
	case TypeIncomeReceived:
		p := l.state(m.ISIN, m.CodNeg)
		p.incRec += int64(*m.Value)
		l.cash += int64(*m.Value)
		l.income = append(l.income, IncomeItem{Date: m.TradeDate, ISIN: m.ISIN, CodNeg: p.codneg, Type: TypeIncomeReceived, MovementID: &id,
			Gross: *m.Value, Net: *m.Value, CreditedOn: "recorded", Description: fmt.Sprintf("provento recebido %s (registrado)%s", *m.Value, noteSuffix(m.Note))})
		l.add(Entry{Date: m.TradeDate, Kind: "movement", Type: m.Type, MovementID: &id, ISIN: m.ISIN, CodNeg: p.codneg, CashDelta: *m.Value,
			Description: fmt.Sprintf("provento recebido %s (registrado)", *m.Value)})
	case TypeDeposit:
		l.cash += int64(*m.Value)
		l.flows = append(l.flows, Flow{Date: m.TradeDate, Kind: TypeDeposit, Amount: *m.Value, MovementID: &id})
		l.add(Entry{Date: m.TradeDate, Kind: "flow", Type: m.Type, MovementID: &id, CashDelta: *m.Value, Description: fmt.Sprintf("aporte %s", *m.Value)})
	case TypeWithdrawal:
		if int64(*m.Value) > l.cash {
			return fmt.Errorf("portfolio: withdrawal of %s on %s exceeds the cash balance (%s) — movement #%d", *m.Value, m.TradeDate, dec.Cents(l.cash), m.ID)
		}
		l.cash -= int64(*m.Value)
		l.flows = append(l.flows, Flow{Date: m.TradeDate, Kind: TypeWithdrawal, Amount: *m.Value, MovementID: &id})
		l.add(Entry{Date: m.TradeDate, Kind: "flow", Type: m.Type, MovementID: &id, CashDelta: -*m.Value, Description: fmt.Sprintf("retirada %s", *m.Value)})
	}
	return nil
}

func (l *ledger) noteFees(p *posState, m *Movement) {
	if m.Fees > 0 {
		p.feesInformed = true
	} else {
		p.feesMissing = true
	}
}

// --- derived answers --------------------------------------------------------

// Positions derives the positions of a portfolio on a date.
func (s *Service) Positions(ctx context.Context, p PositionsParams) (*PositionsResult, error) {
	pf, err := loadPortfolio(ctx, s.db, orDefault(p.Portfolio))
	if err != nil {
		return nil, err
	}
	at := p.At
	if at.IsZero() {
		if at, err = lastTradeDate(ctx, s.db); err != nil {
			return nil, err
		}
	}
	l, err := replay(ctx, s.db, pf.ID, at)
	if err != nil {
		return nil, err
	}
	res := &PositionsResult{Portfolio: pf, At: at, Positions: []Position{}, Flows: l.flows, EventsApplied: l.applied, Warnings: l.warnings, Notes: Notes, Cash: dec.Cents(l.cash)}
	if res.Flows == nil {
		res.Flows = []Flow{}
	}
	if res.EventsApplied == nil {
		res.EventsApplied = []int64{}
	}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	for _, f := range l.flows {
		switch {
		case f.InKind && f.Kind == TypeDeposit:
			res.TransfersIn += f.Amount
		case f.InKind:
			res.TransfersOut += f.Amount
		case f.Kind == TypeDeposit:
			res.Deposits += f.Amount
			if f.Implicit {
				res.ImplicitDeposits += f.Amount
			}
		default:
			res.Withdrawals += f.Amount
		}
	}
	for _, isin := range l.order {
		st := l.pos[isin]
		codneg := currentTicker(ctx, s.db, isin)
		if codneg == "" {
			codneg = st.codneg
		}
		res.TotalRealized += dec.Cents(st.realized)
		res.TotalIncomeEstimated += dec.Cents(st.incEst)
		res.TotalIncomeRecorded += dec.Cents(st.incRec)
		if st.qty <= 0 && len(st.fractions) == 0 {
			if st.realized != 0 || st.incEst != 0 || st.incRec != 0 {
				res.Closed = append(res.Closed, ClosedPosition{ISIN: isin, CodNeg: codneg, Realized: dec.Cents(st.realized), IncomeEstimated: dec.Cents(st.incEst), IncomeRecorded: dec.Cents(st.incRec)})
			}
			continue
		}
		pos := Position{ISIN: isin, CodNeg: codneg, Quantity: st.qty, Cost: dec.Cents(st.cost), FeesInformed: !st.feesMissing, Fractions: st.fractions,
			Realized: dec.Cents(st.realized), IncomeEstimated: dec.Cents(st.incEst), IncomeRecorded: dec.Cents(st.incRec), EventsApplied: st.events}
		if pos.EventsApplied == nil {
			pos.EventsApplied = []int64{}
		}
		if st.qty > 0 {
			pos.AveragePrice = new(big.Rat).SetFrac64(st.cost, st.qty*100).FloatString(4)
		}
		close, closeDate, fatcot, err := lastClose(ctx, s.db, isin, at)
		if err != nil {
			return nil, err
		}
		if closeDate.IsZero() {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s (%s): no quote in the base up to %s; not valued", codneg, isin, at))
		} else {
			c := dec.Cents(close)
			pos.LastClose, pos.LastCloseDate = &c, closeDate
			pos.StaleDays = civil.WeekdaysSince(closeDate, at)
			mv := dec.Cents(roundDivBig(new(big.Int).Mul(big.NewInt(st.qty), big.NewInt(close)), big.NewInt(fatcot)))
			un := mv - pos.Cost
			pos.MarketValue, pos.Unrealized = &mv, &un
			res.TotalMarketValue += mv
			res.TotalUnrealized += un
			if pos.StaleDays > 10 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: last quote is from %s (%d weekdays before %s); valued at that close", codneg, closeDate, pos.StaleDays, at))
			}
		}
		if !pos.FeesInformed {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: some buys/sells came without fees; average cost excludes them", codneg))
		}
		res.TotalCost += pos.Cost
		res.Positions = append(res.Positions, pos)
	}
	res.TotalValue = res.TotalMarketValue + res.Cash
	res.Revision, err = store.Revision(ctx, s.db)
	return res, err
}

// Statement lists the book entries in a date range with the running cash.
func (s *Service) Statement(ctx context.Context, p StatementParams) (*StatementResult, error) {
	pf, err := loadPortfolio(ctx, s.db, orDefault(p.Portfolio))
	if err != nil {
		return nil, err
	}
	to := p.To
	if to.IsZero() {
		if to, err = lastTradeDate(ctx, s.db); err != nil {
			return nil, err
		}
	}
	l, err := replay(ctx, s.db, pf.ID, to)
	if err != nil {
		return nil, err
	}
	res := &StatementResult{Portfolio: pf, From: p.From, To: to, Entries: []Entry{}, Flows: []Flow{}, Cash: dec.Cents(l.cash), Warnings: l.warnings, Notes: Notes}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	for _, e := range l.entries {
		if p.From.IsZero() || !e.Date.Before(p.From) {
			res.Entries = append(res.Entries, e)
		}
	}
	for _, f := range l.flows {
		if p.From.IsZero() || !f.Date.Before(p.From) {
			res.Flows = append(res.Flows, f)
		}
	}
	if len(res.Entries) > 0 && res.From.IsZero() {
		res.From = res.Entries[0].Date
	}
	res.Revision, err = store.Revision(ctx, s.db)
	return res, err
}

func lastTradeDate(ctx context.Context, q store.Querier) (civil.Date, error) {
	var d sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM observations`).Scan(&d); err != nil {
		return civil.Date{}, err
	}
	if !d.Valid {
		return civil.Today(), nil
	}
	return civil.Parse(d.String)
}

// lastClose returns the most recent close for the ISIN on or before the
// date (the most traded instrument of that day), with its quotation factor.
func lastClose(ctx context.Context, q store.Querier, isin string, at civil.Date) (close int64, on civil.Date, fatcot int64, err error) {
	var d string
	err = q.QueryRowContext(ctx, `SELECT trade_date, preult, fatcot FROM observations WHERE codisi = ? AND trade_date <= ? ORDER BY trade_date DESC, totneg DESC LIMIT 1`, isin, at.String()).Scan(&d, &close, &fatcot)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, civil.Date{}, 1, nil
	}
	if err != nil {
		return 0, civil.Date{}, 1, err
	}
	if fatcot <= 0 {
		fatcot = 1
	}
	on, _ = civil.Parse(d)
	return close, on, fatcot, nil
}

// roundDivBig returns a/b rounded half away from zero, as int64.
func roundDivBig(a, b *big.Int) int64 {
	num := new(big.Int).Mul(a, big.NewInt(2))
	num.Add(num, b)
	den := new(big.Int).Mul(b, big.NewInt(2))
	// floor((2a + b) / 2b) == round(a/b) for a >= 0
	q := new(big.Int).Div(num, den)
	return q.Int64()
}

// ratToCents converts an amount in R$ to cents, rounded half up.
func ratToCents(r *big.Rat) int64 {
	cents := new(big.Rat).Mul(r, big.NewRat(100, 1))
	return roundDivBig(cents.Num(), cents.Denom())
}

func deref(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func noteSuffix(note string) string {
	if strings.TrimSpace(note) == "" {
		return ""
	}
	return ": " + strings.TrimSpace(note)
}

// prevTradeDate returns the last date in the base calendar before d (zero if none).
func prevTradeDate(ctx context.Context, q store.Querier, d civil.Date) (civil.Date, error) {
	var s sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT MAX(trade_date) FROM observations WHERE trade_date < ?`, d.String()).Scan(&s); err != nil {
		return civil.Date{}, err
	}
	if !s.Valid {
		return civil.Date{}, nil
	}
	return civil.Parse(s.String)
}
