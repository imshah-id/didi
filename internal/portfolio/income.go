package portfolio

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// IncomeItem is one cash distribution the portfolio received or is estimated
// to have received (PRD-F11 RF-36).
type IncomeItem struct {
	Date         civil.Date `json:"date"` // credit date
	ISIN         string     `json:"isin"`
	CodNeg       string     `json:"codneg"`
	Type         string     `json:"type"` // dividendo | jcp | rendimento | provento_dinheiro | provento_recebido
	EventID      *int64     `json:"event_id,omitempty"`
	MovementID   *int64     `json:"movement_id,omitempty"`
	Quantity     int64      `json:"quantity,omitempty"` // position on the com date (estimates)
	ComDate      civil.Date `json:"com_date"`
	UnitValue    string     `json:"unit_value,omitempty"` // gross per unit (estimates)
	Gross        dec.Cents  `json:"gross"`
	Withholding  dec.Cents  `json:"withholding"` // IRRF on JCP by the dated table; zero otherwise
	Net          dec.Cents  `json:"net"`         // what was credited to cash
	Estimated    bool       `json:"estimated"`
	Superseded   bool       `json:"superseded,omitempty"`    // estimate replaced by a recorded income (not counted)
	SupersededBy *int64     `json:"superseded_by,omitempty"` // id of that provento_recebido movement
	CreditedOn   string     `json:"credited_on"`             // payment | ex | recorded
	Description  string     `json:"description"`
}

// IncomeParams select a portfolio, a window and a grouping.
type IncomeParams struct {
	Portfolio string
	From, To  civil.Date
	By        string // month | type | isin | "" (no grouping)
}

// IncomeGroup aggregates items by month, type or ISIN.
type IncomeGroup struct {
	Key         string    `json:"key"`
	Items       int       `json:"items"`
	Gross       dec.Cents `json:"gross"`
	Withholding dec.Cents `json:"withholding"`
	Net         dec.Cents `json:"net"`
	Estimated   dec.Cents `json:"estimated"` // net
	Recorded    dec.Cents `json:"recorded"`
}

// IncomeResult answers Income.
type IncomeResult struct {
	Revision         int64         `json:"revision"`
	Portfolio        Portfolio     `json:"portfolio"`
	From             civil.Date    `json:"from"`
	To               civil.Date    `json:"to"`
	By               string        `json:"by,omitempty"`
	Items            []IncomeItem  `json:"items"`
	Groups           []IncomeGroup `json:"groups,omitempty"`
	TotalGross       dec.Cents     `json:"total_gross"`
	TotalWithholding dec.Cents     `json:"total_withholding"`
	TotalNet         dec.Cents     `json:"total_net"`
	TotalEstimated   dec.Cents     `json:"total_estimated"` // net
	TotalRecorded    dec.Cents     `json:"total_recorded"`
	Warnings         []string      `json:"warnings"`
	Notes            []string      `json:"notes"`
}

// IncomeNotes are added to the common Notes.
var IncomeNotes = []string{
	"'gross' is quantity × gross value per unit; 'withholding' is the IRRF on JCP by the dated table (15% to 2025-12-31, 17.5% from 2026-01-01); 'net' is what was credited to cash. Dividends and FII income carry no withholding here: the retention of Lei 15.270/2025 depends on monthly totals per payer that this base cannot know.",
	"Items with estimated=true come from confirmed events × position on the com date; items with credited_on='recorded' are 'provento_recebido' movements and count at face value. A superseded estimate (replaced by a recorded income of the same ISIN credited within 7 days, the closest in amount) is listed for transparency but excluded from every total.",
}

// Income lists the distributions credited in the window, optionally grouped.
func (s *Service) Income(ctx context.Context, p IncomeParams) (*IncomeResult, error) {
	pf, err := loadPortfolio(ctx, s.db, orDefault(p.Portfolio))
	if err != nil {
		return nil, err
	}
	if p.By != "" && p.By != "month" && p.By != "type" && p.By != "isin" {
		return nil, fmt.Errorf("portfolio: 'by' must be month, type or isin (got %q)", p.By)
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
	l, err := replay(ctx, s.db, pf.ID, to)
	if err != nil {
		return nil, err
	}
	res := &IncomeResult{Portfolio: pf, From: p.From, To: to, By: p.By, Items: []IncomeItem{}, Warnings: l.warnings, Notes: append(append([]string{}, Notes...), IncomeNotes...)}
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	groups := map[string]*IncomeGroup{}
	for _, it := range l.income {
		if !p.From.IsZero() && it.Date.Before(p.From) {
			continue
		}
		if ticker := currentTicker(ctx, s.db, it.ISIN); ticker != "" {
			it.CodNeg = ticker
		}
		res.Items = append(res.Items, it)
		if it.Superseded {
			continue
		}
		res.TotalGross += it.Gross
		res.TotalWithholding += it.Withholding
		res.TotalNet += it.Net
		if it.Estimated {
			res.TotalEstimated += it.Net
		} else {
			res.TotalRecorded += it.Net
		}
		if p.By == "" {
			continue
		}
		key := ""
		switch p.By {
		case "month":
			key = it.Date.String()[:7]
		case "type":
			key = it.Type
		case "isin":
			key = it.CodNeg + " " + it.ISIN
		}
		g := groups[key]
		if g == nil {
			g = &IncomeGroup{Key: key}
			groups[key] = g
		}
		g.Items++
		g.Gross += it.Gross
		g.Withholding += it.Withholding
		g.Net += it.Net
		if it.Estimated {
			g.Estimated += it.Net
		} else {
			g.Recorded += it.Net
		}
	}
	sort.SliceStable(res.Items, func(i, j int) bool {
		if res.Items[i].Date != res.Items[j].Date {
			return res.Items[i].Date.Before(res.Items[j].Date)
		}
		return res.Items[i].CodNeg < res.Items[j].CodNeg
	})
	if p.By != "" {
		res.Groups = []IncomeGroup{}
		for _, g := range groups {
			res.Groups = append(res.Groups, *g)
		}
		sort.Slice(res.Groups, func(i, j int) bool { return res.Groups[i].Key < res.Groups[j].Key })
	}
	if len(res.Items) > 0 && res.From.IsZero() {
		res.From = res.Items[0].Date
	}
	res.Revision, err = store.Revision(ctx, s.db)
	return res, err
}

// ErrNoMovements is returned when a portfolio has nothing to derive from.
var ErrNoMovements = errors.New("portfolio: no active movements")
