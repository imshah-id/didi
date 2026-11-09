package portfolio

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/phbpx/didi/internal/benchmarks"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Cash modes (PRD-F11 §10 item 1).
const (
	// CashModeImplicit values cash as part of the portfolio; external flows
	// are the explicit and implicit deposits/withdrawals (ADR-0002 D2).
	CashModeImplicit = "implicit"
	// CashModeNone measures the assets alone: every purchase is an inflow,
	// every sale and every distribution an outflow, cash is outside.
	CashModeNone = "none"
)

// PerformanceParams select a portfolio, a window and the comparisons.
type PerformanceParams struct {
	Portfolio string
	From, To  civil.Date
	Benchmark string // "" = no comparison; CDI, SELIC or a ticker (BOVA11...)
	Real      bool   // deflate the TWR by the IPCA (whole months)
	Rolling   bool   // include the daily rows
	CashMode  string // implicit (default) | none
}

// PerformanceRow is one trading day of the valuation.
type PerformanceRow struct {
	Date        civil.Date `json:"date"`
	MarketValue dec.Cents  `json:"market_value"`
	Cash        dec.Cents  `json:"cash"`
	Value       dec.Cents  `json:"value"` // what the TWR measures: market value + cash, or market value alone in cash-mode none
	Flow        dec.Cents  `json:"flow"`  // external flow of the day, start-of-day convention (+ in, − out)
	Return      *float64   `json:"return,omitempty"`
	Index       float64    `json:"index"`    // cumulative TWR index, 1 on the base date
	Drawdown    float64    `json:"drawdown"` // from the running peak of the index, ≤ 0
}

// RealLeg is the inflation-deflated view of the TWR (RF-38).
type RealLeg struct {
	Inflation          benchmarks.Inflation `json:"inflation"`
	From               civil.Date           `json:"from"`
	To                 civil.Date           `json:"to"` // clipped to the last published month
	NominalTotalReturn float64              `json:"nominal_total_return"`
	RealTotalReturn    float64              `json:"real_total_return"`
	RealCAGR           float64              `json:"real_cagr"`
	Clipped            bool                 `json:"clipped"`
	ClipReason         string               `json:"clip_reason,omitempty"`
}

// PerformanceResult answers Performance (RF-37, RF-38).
type PerformanceResult struct {
	Revision  int64     `json:"revision"`
	Portfolio Portfolio `json:"portfolio"`
	CashMode  string    `json:"cash_mode"`
	Requested struct {
		From civil.Date `json:"from"`
		To   civil.Date `json:"to"`
	} `json:"requested"`
	BaseDate     civil.Date `json:"base_date"` // trading day before 'from'; index = 1 there
	From         civil.Date `json:"from"`      // effective: first trading day measured
	To           civil.Date `json:"to"`
	Observations int        `json:"observations"` // trading days measured

	StartValue       dec.Cents `json:"start_value"` // on base_date
	EndValue         dec.Cents `json:"end_value"`
	Deposits         dec.Cents `json:"deposits"`          // in the window, by the cash mode's definition
	Withdrawals      dec.Cents `json:"withdrawals"`       // idem
	ImplicitDeposits dec.Cents `json:"implicit_deposits"` // cash-mode implicit only
	TransfersIn      dec.Cents `json:"transfers_in"`      // in kind, at cost
	TransfersOut     dec.Cents `json:"transfers_out"`
	NetFlows         dec.Cents `json:"net_flows"` // deposits − withdrawals (incl. in kind)

	// Result of the window in R$: total = end − start − net flows; realized
	// and income are the deltas of the book; unrealized is the residual
	// (so it also carries pending fractions and bonus cost effects).
	Result struct {
		Total      dec.Cents `json:"total"`
		Realized   dec.Cents `json:"realized"`
		Income     dec.Cents `json:"income"`
		Unrealized dec.Cents `json:"unrealized"`
	} `json:"result"`

	TWR     float64            `json:"twr"`
	MWR     *float64           `json:"mwr,omitempty"` // annual rate (XIRR); nil when it cannot be solved
	MWRNote string             `json:"mwr_note,omitempty"`
	Summary indicators.Summary `json:"summary"` // over the TWR index: CAGR, volatility, drawdown, best/worst day

	Benchmark *benchmarks.Comparison `json:"benchmark,omitempty"`
	Real      *RealLeg               `json:"real,omitempty"`

	Flows    []Flow           `json:"flows"`
	Rolling  []PerformanceRow `json:"rolling,omitempty"`
	Warnings []string         `json:"warnings"`
	Notes    []string         `json:"notes"`
}

// PerformanceNotes are added to the common Notes.
var PerformanceNotes = []string{
	"TWR chains daily factors V_t / (V_{t−1} + F_t) with the external flows of the day at the START of the day; it measures the assets regardless of when money came in. MWR is the annual rate (XIRR, days/365.25) that zeroes the flows plus the final value: how the person's money did. CAGR, volatility and drawdown come from the daily TWR index with the same conventions as 'indicators'.",
	"Cash mode 'implicit' (default): the portfolio is positions + cash at 0%; flows are the explicit and IMPLICIT deposits/withdrawals and in-kind transfers at cost. Cash mode 'none': assets only; each purchase is an inflow, each sale and each distribution an outflow (income leaves the portfolio the day it is credited).",
	"Positions are valued at the last close on or before each day (a day without a trade keeps the previous close). Estimated income is gross for dividends/FII income and net of IRRF for JCP; nothing here is net of other taxes. A benchmark leg follows the conventions of 'compare' (proxy ETFs, CDI from Banco Central rates); the real leg follows 'real' (IPCA over whole months, clipped to the last published month).",
}

// Performance values the portfolio day by day and derives TWR, MWR and risk.
func (s *Service) Performance(ctx context.Context, p PerformanceParams) (*PerformanceResult, error) {
	pf, err := loadPortfolio(ctx, s.db, orDefault(p.Portfolio))
	if err != nil {
		return nil, err
	}
	if p.CashMode == "" {
		p.CashMode = CashModeImplicit
	}
	if p.CashMode != CashModeImplicit && p.CashMode != CashModeNone {
		return nil, fmt.Errorf("portfolio: cash mode must be %q or %q (got %q)", CashModeImplicit, CashModeNone, p.CashMode)
	}
	to := p.To
	if to.IsZero() {
		if to, err = lastTradeDate(ctx, s.db); err != nil {
			return nil, err
		}
	}
	if !p.From.IsZero() && to.Before(p.From) {
		return nil, fmt.Errorf("portfolio: 'to' (%s) is before 'from' (%s)", to, p.From)
	}
	bk, err := loadBook(ctx, s.db, pf.ID, to)
	if err != nil {
		return nil, err
	}
	if len(bk.items) == 0 || bk.first.IsZero() {
		return nil, fmt.Errorf("%w in %q up to %s", ErrNoMovements, pf.Name, to)
	}
	res := &PerformanceResult{Portfolio: pf, CashMode: p.CashMode, Flows: []Flow{}, Warnings: []string{}, Notes: append(append([]string{}, Notes...), PerformanceNotes...)}
	res.Requested.From, res.Requested.To = p.From, p.To
	res.Warnings = append(res.Warnings, bk.warnings...)

	// Effective start: the first movement, or 'from' when later.
	start := bk.first
	if !p.From.IsZero() && p.From.After(start) {
		start = p.From
	} else if !p.From.IsZero() && p.From.Before(start) {
		res.Warnings = append(res.Warnings, fmt.Sprintf("'from' %s is before the first movement (%s); the window starts there", p.From, start))
	}
	if start.After(to) {
		return nil, fmt.Errorf("portfolio: first movement (%s) is after 'to' (%s)", start, to)
	}
	base, err := prevTradeDate(ctx, s.db, start)
	if err != nil {
		return nil, err
	}
	if base.IsZero() {
		base = start.AddDays(-1)
	}
	res.BaseDate = base

	// Replay everything before 'start' to get the opening state.
	l := newLedger(bk)
	l.warnings = nil
	k := 0
	for ; k < len(bk.items) && bk.items[k].date.Before(start); k++ {
		if err := l.apply(bk.items[k], bk.superseded); err != nil {
			return nil, err
		}
	}
	// Closes: carry-forward state seeded with the last close up to the base
	// date, then every observation in (base, to].
	last := map[string]closeInfo{}
	for _, isin := range bk.isins {
		c, on, fatcot, err := lastClose(ctx, s.db, isin, base)
		if err != nil {
			return nil, err
		}
		if !on.IsZero() {
			last[isin] = closeInfo{close: c, fatcot: fatcot, on: on}
		}
	}
	byDay, err := loadCloses(ctx, s.db, bk.isins, base, to)
	if err != nil {
		return nil, err
	}
	calendar, err := tradeDates(ctx, s.db, start, to)
	if err != nil {
		return nil, err
	}
	if len(calendar) == 0 {
		return nil, fmt.Errorf("portfolio: no trading day in the base between %s and %s", start, to)
	}

	value := func() (mv, total int64) {
		mv, _ = l.marketValue(last)
		total = mv
		if p.CashMode == CashModeImplicit {
			total += l.cash
		}
		return mv, total
	}
	startMV, startValue := value()
	startRealized, startIncome := l.totals()
	res.StartValue = dec.Cents(startValue)

	idx := 1.0
	peak := 1.0
	pts := []indicators.Point{{Date: base, Close: 1}}
	rows := []PerformanceRow{{Date: base, MarketValue: dec.Cents(startMV), Cash: dec.Cents(l.cash), Value: dec.Cents(startValue), Index: 1}}
	type dated struct {
		date civil.Date
		amt  int64
	}
	var mwrFlows []dated
	prevValue := startValue
	for _, t := range calendar {
		nFlows, nEntries := len(l.flows), len(l.entries)
		for ; k < len(bk.items) && !bk.items[k].date.After(t); k++ {
			if err := l.apply(bk.items[k], bk.superseded); err != nil {
				return nil, err
			}
		}
		// Flows of the day by the cash mode's definition.
		var flow int64
		for _, f := range l.flows[nFlows:] {
			if p.CashMode == CashModeNone && !f.InKind {
				continue
			}
			res.Flows = append(res.Flows, f)
			flow += signed(f)
		}
		if p.CashMode == CashModeNone {
			for _, e := range l.entries[nEntries:] {
				if e.Kind == "flow" || e.CashDelta == 0 {
					continue
				}
				f := Flow{Date: e.Date, Kind: TypeDeposit, Amount: -e.CashDelta, MovementID: e.MovementID, EventID: e.EventID, Reason: e.Type}
				if e.CashDelta > 0 {
					f.Kind, f.Amount = TypeWithdrawal, e.CashDelta
				}
				if e.Estimated {
					f.Reason += " (estimated)"
				}
				res.Flows = append(res.Flows, f)
				flow += signed(f)
			}
		}
		for _, c := range byDay[t] {
			last[c.isin] = c.info
		}
		mv, v := value()
		denom := prevValue + flow
		var ret *float64
		switch {
		case denom > 0 && v >= 0:
			r := float64(v)/float64(denom) - 1
			ret = &r
			idx *= 1 + r
		case denom == 0 && v == 0:
			// nothing invested yet (or fully liquidated): flat day
		default:
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: start value %s plus flows %s is not positive while the end value is %s; the day's return was set to 0 (start-of-day flow convention)", t, dec.Cents(prevValue), dec.Cents(flow), dec.Cents(v)))
		}
		if idx > peak {
			peak = idx
		}
		row := PerformanceRow{Date: t, MarketValue: dec.Cents(mv), Cash: dec.Cents(l.cash), Value: dec.Cents(v), Flow: dec.Cents(flow), Return: ret, Index: idx, Drawdown: idx/peak - 1}
		if p.CashMode == CashModeNone {
			row.Cash = 0
		}
		rows = append(rows, row)
		pts = append(pts, indicators.Point{Date: t, Close: idx})
		if flow != 0 {
			mwrFlows = append(mwrFlows, dated{t, -flow})
		}
		prevValue = v
	}
	_, endValue := value()
	endRealized, endIncome := l.totals()
	l.finish()
	res.Warnings = append(res.Warnings, l.warnings...)

	res.From, res.To, res.Observations = calendar[0], calendar[len(calendar)-1], len(calendar)
	res.EndValue = dec.Cents(endValue)
	for _, f := range res.Flows {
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
	res.NetFlows = res.Deposits + res.TransfersIn - res.Withdrawals - res.TransfersOut
	res.Result.Total = res.EndValue - res.StartValue - res.NetFlows
	res.Result.Realized = dec.Cents(endRealized - startRealized)
	res.Result.Income = dec.Cents(endIncome - startIncome)
	if p.CashMode == CashModeNone {
		// Income left the portfolio as an outflow: it is not part of the
		// assets' result; realized gains are (the sale proceeds left too, but
		// the position's value fell by its cost... both are in 'total').
		res.Result.Income = 0
	}
	res.Result.Unrealized = res.Result.Total - res.Result.Realized - res.Result.Income

	res.TWR = idx - 1
	res.Summary = indicators.Summarize(pts, indicators.Params{})
	if p.Rolling {
		res.Rolling = rows
	}

	// MWR: the opening value is an outflow on the base date, the end value an
	// inflow on 'to'.
	var cfs []dated
	if startValue > 0 {
		cfs = append(cfs, dated{base, -startValue})
	}
	cfs = append(cfs, mwrFlows...)
	cfs = append(cfs, dated{res.To, endValue})
	dates := make([]civil.Date, len(cfs))
	amts := make([]float64, len(cfs))
	for i, c := range cfs {
		dates[i], amts[i] = c.date, float64(c.amt)/100
	}
	if r, note := xirr(dates, amts); note == "" {
		res.MWR = &r
	} else {
		res.MWRNote = note
	}

	// Stale or missing quotes at the end.
	for _, isin := range l.order {
		st := l.pos[isin]
		if st.qty <= 0 {
			continue
		}
		c, ok := last[isin]
		switch {
		case !ok:
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s (%s): no quote in the base up to %s; valued at zero", st.codneg, isin, res.To))
		case civil.WeekdaysSince(c.on, res.To) > 10:
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: last quote is from %s (%d weekdays before %s); valued at that close", st.codneg, c.on, civil.WeekdaysSince(c.on, res.To), res.To))
		}
	}

	if p.Benchmark != "" {
		bm := s.benchmarks()
		cmp, err := bm.CompareSeries(ctx, benchmarks.Leg{Name: pf.Name, Kind: "portfolio", Source: "twr", Describes: "daily TWR index of the portfolio (cash mode " + p.CashMode + ")"}, pts, p.Benchmark, base, res.To)
		if err != nil {
			return nil, err
		}
		res.Benchmark = cmp
	}
	if p.Real {
		d, err := s.benchmarks().Deflator(ctx, benchmarks.SeriesIPCA, base, res.To)
		if err != nil {
			return nil, err
		}
		leg := &RealLeg{Inflation: d.Inflation, From: base, To: d.To, Clipped: d.Clipped, ClipReason: d.ClipReason}
		// Nominal leg up to the (possibly clipped) end.
		nominal := idx - 1
		if d.Clipped {
			nominal = 0
			for _, pt := range pts {
				if !pt.Date.After(d.To) {
					nominal = pt.Close - 1
					leg.To = pt.Date
				}
			}
		}
		leg.NominalTotalReturn = nominal
		leg.RealTotalReturn, leg.RealCAGR = benchmarks.Deflate(nominal, d.Inflation.Accumulated, base, leg.To)
		res.Real = leg
	}
	res.Revision, err = store.Revision(ctx, s.db)
	if res.Benchmark != nil {
		res.Benchmark.Revision = res.Revision
	}
	return res, err
}

func (s *Service) benchmarks() *benchmarks.Service {
	return benchmarks.New(s.db, query.New(s.db), events.New(s.db))
}

// totals sums realized results and income over every position.
func (l *ledger) totals() (realized, income int64) {
	for _, p := range l.pos {
		realized += p.realized
		income += p.incEst + p.incRec
	}
	return realized, income
}

func signed(f Flow) int64 {
	if f.Kind == TypeDeposit {
		return int64(f.Amount)
	}
	return -int64(f.Amount)
}

type dayClose struct {
	isin string
	info closeInfo
}

// loadCloses returns, per trading date in (after, to], the close of each ISIN
// (most traded instrument of the day when the ISIN has more than one).
func loadCloses(ctx context.Context, q store.Querier, isins []string, after, to civil.Date) (map[civil.Date][]dayClose, error) {
	out := map[civil.Date][]dayClose{}
	if len(isins) == 0 {
		return out, nil
	}
	args := []any{}
	for _, is := range isins {
		args = append(args, is)
	}
	args = append(args, after.String(), to.String())
	rows, err := q.QueryContext(ctx, `SELECT codisi, trade_date, preult, fatcot FROM observations WHERE codisi IN (`+strings.TrimSuffix(strings.Repeat("?,", len(isins)), ",")+`)
		AND trade_date > ? AND trade_date <= ? ORDER BY trade_date, codisi, totneg DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var isin, d string
		var close, fatcot int64
		if err := rows.Scan(&isin, &d, &close, &fatcot); err != nil {
			return nil, err
		}
		if seen[isin+d] {
			continue
		}
		seen[isin+d] = true
		if fatcot <= 0 {
			fatcot = 1
		}
		date, _ := civil.Parse(d)
		out[date] = append(out[date], dayClose{isin: isin, info: closeInfo{close: close, fatcot: fatcot, on: date}})
	}
	return out, rows.Err()
}

// tradeDates lists the base calendar between two dates, inclusive.
func tradeDates(ctx context.Context, q store.Querier, from, to civil.Date) ([]civil.Date, error) {
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT trade_date FROM observations WHERE trade_date >= ? AND trade_date <= ? ORDER BY trade_date`, from.String(), to.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []civil.Date
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		d, _ := civil.Parse(s)
		out = append(out, d)
	}
	return out, rows.Err()
}

// xirr solves the annual rate that zeroes the net present value of dated
// cash flows (negative = invested, positive = received), by bisection. It
// returns a note instead of a rate when the problem has no solution in
// (−99%, +1000%) or the flows have no sign change.
func xirr(dates []civil.Date, amounts []float64) (float64, string) {
	if len(dates) < 2 {
		return 0, "fewer than two cash flows"
	}
	neg, pos := false, false
	for _, a := range amounts {
		if a < 0 {
			neg = true
		}
		if a > 0 {
			pos = true
		}
	}
	if !neg || !pos {
		return 0, "cash flows have no sign change (nothing invested or nothing left)"
	}
	t0 := dates[0]
	for _, d := range dates {
		if d.Before(t0) {
			t0 = d
		}
	}
	years := make([]float64, len(dates))
	for i, d := range dates {
		years[i] = d.Time().Sub(t0.Time()).Hours() / 24 / 365.25
	}
	npv := func(r float64) float64 {
		var v float64
		for i, a := range amounts {
			v += a / math.Pow(1+r, years[i])
		}
		return v
	}
	lo, hi := -0.99, 10.0
	flo, fhi := npv(lo), npv(hi)
	if math.IsNaN(flo) || math.IsNaN(fhi) || flo*fhi > 0 {
		return 0, "no rate in (−99%, +1000%) zeroes the flows; MWR omitted"
	}
	for i := 0; i < 200; i++ {
		mid := (lo + hi) / 2
		fm := npv(mid)
		if math.Abs(fm) < 1e-9 || hi-lo < 1e-12 {
			return mid, ""
		}
		if (fm < 0) == (flo < 0) {
			lo, flo = mid, fm
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2, ""
}
