package portfolio

import (
	"context"
	"fmt"
	"sort"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// SaleItem is one sale (venda or venda_fracao) with the cost written off and
// the realized result, as the ledger computed them (RF-39).
type SaleItem struct {
	Date         civil.Date `json:"date"`
	ISIN         string     `json:"isin"`
	CodNeg       string     `json:"codneg"`
	Class        string     `json:"class"`
	ClassSource  string     `json:"class_source"` // rule | override
	Type         string     `json:"type"`         // venda | venda_fracao
	MovementID   int64      `json:"movement_id"`
	EventID      *int64     `json:"event_id,omitempty"` // venda_fracao: the stock event
	Quantity     int64      `json:"quantity"`           // 0 for a fraction (see FractionQuantity)
	FractionQty  string     `json:"fraction_quantity,omitempty"`
	Price        *dec.Cents `json:"price,omitempty"`
	Gross        dec.Cents  `json:"gross"`  // quantity × price, or the auction proceeds
	Fees         dec.Cents  `json:"fees"`   // as informed; never estimated
	Net          dec.Cents  `json:"net"`    // gross − fees
	Cost         dec.Cents  `json:"cost"`   // average cost written off
	Result       dec.Cents  `json:"result"` // net − cost
	FeesInformed bool       `json:"fees_informed"`
	Account      string     `json:"account,omitempty"`
}

// SalesParams select a portfolio and a window (year, or from/to).
type SalesParams struct {
	Portfolio string
	Year      int
	From, To  civil.Date
}

// SalesGroup sums the sales of one class inside one month.
type SalesGroup struct {
	Class  string    `json:"class"`
	Sales  int       `json:"sales"`
	Gross  dec.Cents `json:"gross"`
	Fees   dec.Cents `json:"fees"`
	Net    dec.Cents `json:"net"`
	Cost   dec.Cents `json:"cost"`
	Result dec.Cents `json:"result"`
}

// SalesMonth sums one month, with the breakdown by class.
type SalesMonth struct {
	Month   string       `json:"month"` // YYYY-MM
	Sales   int          `json:"sales"`
	Gross   dec.Cents    `json:"gross"`
	Fees    dec.Cents    `json:"fees"`
	Net     dec.Cents    `json:"net"`
	Cost    dec.Cents    `json:"cost"`
	Result  dec.Cents    `json:"result"`
	Classes []SalesGroup `json:"classes"`
}

// SalesResult answers Sales.
type SalesResult struct {
	Revision    int64        `json:"revision"`
	Portfolio   Portfolio    `json:"portfolio"`
	From        civil.Date   `json:"from"`
	To          civil.Date   `json:"to"`
	Items       []SaleItem   `json:"items"`
	Months      []SalesMonth `json:"months"`
	ByClass     []SalesGroup `json:"by_class"` // whole window
	Classes     []AssetClass `json:"classes"`  // of the ISINs sold
	TotalGross  dec.Cents    `json:"total_gross"`
	TotalFees   dec.Cents    `json:"total_fees"`
	TotalNet    dec.Cents    `json:"total_net"`
	TotalCost   dec.Cents    `json:"total_cost"`
	TotalResult dec.Cents    `json:"total_result"`
	Warnings    []string     `json:"warnings"`
	Notes       []string     `json:"notes"`
}

// SalesNotes are added to the common Notes.
var SalesNotes = []string{
	"This is an INPUT for the person's own tax work, not a tax computation: Didi does not know the monthly totals across brokers, the exemptions, the loss carry-forward or the day-trade rules (ADR-0002 D3). Monthly gross by class is shown because the rules differ by class.",
	"'result' is net proceeds (gross − fees as informed; fees are never estimated) minus the portfolio's average cost written off by the sale; a fraction sale (venda_fracao) realizes the auction proceeds minus the cost attributed to the fraction.",
	"Classes follow the especi/codbdi table of PRD-F11 §10.1 (source=rule) unless the person fixed them (source=override). 'cota' and 'desconhecida' need a manual class before the month can be read by class.",
}

// Sales lists the sales of a window, by month and class, with the realized result.
func (s *Service) Sales(ctx context.Context, p SalesParams) (*SalesResult, error) {
	pf, err := loadPortfolio(ctx, s.db, orDefault(p.Portfolio))
	if err != nil {
		return nil, err
	}
	from, to := p.From, p.To
	if p.Year != 0 {
		if !from.IsZero() || !to.IsZero() {
			return nil, fmt.Errorf("portfolio: pass either year or from/to, not both")
		}
		from, to = civil.Of(p.Year, 1, 1), civil.Of(p.Year, 12, 31)
	}
	if to.IsZero() {
		if to, err = lastTradeDate(ctx, s.db); err != nil {
			return nil, err
		}
	}
	if !from.IsZero() && to.Before(from) {
		return nil, fmt.Errorf("portfolio: 'to' (%s) is before 'from' (%s)", to, from)
	}
	l, err := replay(ctx, s.db, pf.ID, to)
	if err != nil {
		return nil, err
	}
	res := &SalesResult{Portfolio: pf, From: from, To: to, Items: []SaleItem{}, Months: []SalesMonth{}, ByClass: []SalesGroup{}, Classes: []AssetClass{},
		Warnings: append([]string{}, l.warnings...), Notes: append(append([]string{}, Notes...), SalesNotes...)}

	classes := map[string]AssetClass{}
	months := map[string]*SalesMonth{}
	byClass := map[string]*SalesGroup{}
	for _, it := range l.sales {
		if !from.IsZero() && it.Date.Before(from) {
			continue
		}
		ac, ok := classes[it.ISIN]
		if !ok {
			if ac, err = classOf(ctx, s.db, it.ISIN); err != nil {
				return nil, err
			}
			if t := currentTicker(ctx, s.db, it.ISIN); t != "" {
				ac.CodNeg = t
			}
			classes[it.ISIN] = ac
			if ac.Warning != "" {
				res.Warnings = append(res.Warnings, ac.Warning)
			}
		}
		it.CodNeg, it.Class, it.ClassSource = ac.CodNeg, ac.Class, ac.Source
		res.Items = append(res.Items, it)

		key := it.Date.String()[:7]
		m := months[key]
		if m == nil {
			m = &SalesMonth{Month: key}
			months[key] = m
		}
		m.Sales++
		m.Gross += it.Gross
		m.Fees += it.Fees
		m.Net += it.Net
		m.Cost += it.Cost
		m.Result += it.Result
		gi := -1
		for i := range m.Classes {
			if m.Classes[i].Class == it.Class {
				gi = i
			}
		}
		if gi < 0 {
			m.Classes = append(m.Classes, SalesGroup{Class: it.Class})
			gi = len(m.Classes) - 1
		}
		addSale(&m.Classes[gi], it)
		g := byClass[it.Class]
		if g == nil {
			g = &SalesGroup{Class: it.Class}
			byClass[it.Class] = g
		}
		addSale(g, it)
		res.TotalGross += it.Gross
		res.TotalFees += it.Fees
		res.TotalNet += it.Net
		res.TotalCost += it.Cost
		res.TotalResult += it.Result
	}
	sort.SliceStable(res.Items, func(i, j int) bool {
		if res.Items[i].Date != res.Items[j].Date {
			return res.Items[i].Date.Before(res.Items[j].Date)
		}
		return res.Items[i].MovementID < res.Items[j].MovementID
	})
	for _, m := range months {
		sort.Slice(m.Classes, func(i, j int) bool { return classOrder(m.Classes[i].Class) < classOrder(m.Classes[j].Class) })
		res.Months = append(res.Months, *m)
	}
	sort.Slice(res.Months, func(i, j int) bool { return res.Months[i].Month < res.Months[j].Month })
	for _, g := range byClass {
		res.ByClass = append(res.ByClass, *g)
	}
	sort.Slice(res.ByClass, func(i, j int) bool { return classOrder(res.ByClass[i].Class) < classOrder(res.ByClass[j].Class) })
	for _, ac := range classes {
		res.Classes = append(res.Classes, ac)
	}
	sort.Slice(res.Classes, func(i, j int) bool { return res.Classes[i].CodNeg < res.Classes[j].CodNeg })
	if len(res.Items) > 0 && res.From.IsZero() {
		res.From = res.Items[0].Date
	}
	res.Revision, err = store.Revision(ctx, s.db)
	return res, err
}

func addSale(g *SalesGroup, it SaleItem) {
	g.Sales++
	g.Gross += it.Gross
	g.Fees += it.Fees
	g.Net += it.Net
	g.Cost += it.Cost
	g.Result += it.Result
}

func classOrder(c string) int {
	for i, x := range AllClasses {
		if x == c {
			return i
		}
	}
	return len(AllClasses)
}
