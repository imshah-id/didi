package csvout

import (
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/types/dec"
)

// Positions renders portfolio positions.
func Positions(items []portfolio.Position) Table {
	t := Table{Header: []string{"isin", "codneg", "quantity", "cost", "average_price", "last_close", "last_close_date", "stale_days", "market_value", "unrealized", "realized", "income_estimated", "income_recorded", "fees_informed", "pending_fractions"}}
	for _, x := range items {
		fr := ""
		for i, f := range x.Fractions {
			if i > 0 {
				fr += " "
			}
			fr += f.Quantity + "@" + strconv.FormatInt(f.EventID, 10)
		}
		t.Rows = append(t.Rows, []string{x.ISIN, x.CodNeg, strconv.FormatInt(x.Quantity, 10), x.Cost.String(), x.AveragePrice, pc(x.LastClose), dateStr(x.LastCloseDate),
			strconv.Itoa(x.StaleDays), pc(x.MarketValue), pc(x.Unrealized), x.Realized.String(), x.IncomeEstimated.String(), x.IncomeRecorded.String(), strconv.FormatBool(x.FeesInformed), fr})
	}
	return t
}

// Statement renders statement entries.
func Statement(items []portfolio.Entry) Table {
	t := Table{Header: []string{"date", "kind", "type", "movement_id", "event_id", "isin", "codneg", "quantity_delta", "cash_delta", "cash_after", "implicit", "estimated", "description"}}
	for _, e := range items {
		t.Rows = append(t.Rows, []string{e.Date.String(), e.Kind, e.Type, pi(e.MovementID), pi(e.EventID), e.ISIN, e.CodNeg, strconv.FormatInt(e.QuantityDelta, 10),
			e.CashDelta.String(), e.CashAfter.String(), strconv.FormatBool(e.Implicit), strconv.FormatBool(e.Estimated), e.Description})
	}
	return t
}

// Income renders income items.
func Income(items []portfolio.IncomeItem) Table {
	t := Table{Header: []string{"date", "isin", "codneg", "type", "event_id", "movement_id", "quantity", "com_date", "unit_value", "gross", "withholding", "net", "estimated", "superseded", "credited_on", "description"}}
	for _, x := range items {
		t.Rows = append(t.Rows, []string{x.Date.String(), x.ISIN, x.CodNeg, x.Type, pi(x.EventID), pi(x.MovementID), strconv.FormatInt(x.Quantity, 10), dateStr(x.ComDate), x.UnitValue,
			x.Gross.String(), x.Withholding.String(), x.Net.String(), strconv.FormatBool(x.Estimated), strconv.FormatBool(x.Superseded), x.CreditedOn, x.Description})
	}
	return t
}

// Performance renders the daily valuation rows.
func Performance(rows []portfolio.PerformanceRow) Table {
	t := Table{Header: []string{"date", "market_value", "cash", "value", "flow", "return", "index", "drawdown"}}
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{r.Date.String(), r.MarketValue.String(), r.Cash.String(), r.Value.String(), r.Flow.String(), pf(r.Return), f(r.Index), f(r.Drawdown)})
	}
	return t
}

// Sales renders the sale items of the sales report.
func Sales(items []portfolio.SaleItem) Table {
	t := Table{Header: []string{"date", "isin", "codneg", "class", "class_source", "type", "movement_id", "event_id", "quantity", "fraction_quantity", "price", "gross", "fees", "net", "cost", "result", "fees_informed", "account"}}
	for _, x := range items {
		t.Rows = append(t.Rows, []string{x.Date.String(), x.ISIN, x.CodNeg, x.Class, x.ClassSource, x.Type, strconv.FormatInt(x.MovementID, 10), pi(x.EventID), strconv.FormatInt(x.Quantity, 10), x.FractionQty,
			pc(x.Price), x.Gross.String(), x.Fees.String(), x.Net.String(), x.Cost.String(), x.Result.String(), strconv.FormatBool(x.FeesInformed), x.Account})
	}
	return t
}

// Classes renders asset classes.
func Classes(items []portfolio.AssetClass) Table {
	t := Table{Header: []string{"isin", "codneg", "class", "source", "rule_class", "rule", "tokens", "bdis", "note", "warning"}}
	for _, x := range items {
		t.Rows = append(t.Rows, []string{x.ISIN, x.CodNeg, x.Class, x.Source, x.RuleClass, x.Rule, strings.Join(x.Tokens, " "), strings.Join(x.BDIs, " "), x.Note, x.Warning})
	}
	return t
}

func pc(c *dec.Cents) string {
	if c == nil {
		return ""
	}
	return c.String()
}
