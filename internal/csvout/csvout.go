// Package csvout renders Didi results as CSV (UC-11), the same way for the
// CLI (--csv) and the HTTP API (format=csv). Two dialects:
//
//   - "en" (default): RFC 4180, comma separator, dot decimal — what most
//     tools and notebooks expect;
//   - "br": semicolon separator, comma decimal — what Excel/Sheets in
//     Portuguese open without an import wizard.
//
// Numbers keep the exact decimal text the core produced (no float
// re-formatting of monetary values); dates are ISO (YYYY-MM-DD).
package csvout

import (
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/screen"
	"github.com/phbpx/didi/internal/signals"
)

// Options select the dialect.
type Options struct {
	Locale string // "en" (default) | "br"
}

// Table is a header plus rows of cells (already stringified).
type Table struct {
	Header []string
	Rows   [][]string
}

var numberRe = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// Write renders the table.
func Write(w io.Writer, t Table, o Options) error {
	cw := csv.NewWriter(w)
	br := strings.EqualFold(o.Locale, "br")
	if br {
		cw.Comma = ';'
	}
	cw.UseCRLF = br // Excel-friendly line endings for the BR dialect
	if err := cw.Write(t.Header); err != nil {
		return err
	}
	for _, row := range t.Rows {
		if br {
			row = brNumbers(row)
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func brNumbers(row []string) []string {
	out := make([]string, len(row))
	for i, c := range row {
		if numberRe.MatchString(c) {
			c = strings.Replace(c, ".", ",", 1)
		}
		out[i] = c
	}
	return out
}

func f(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func pf(v *float64) string {
	if v == nil {
		return ""
	}
	return f(*v)
}

func ps(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func pi(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

// History renders raw observations.
func History(items []query.Observation) Table {
	t := Table{Header: []string{"date", "codneg", "tpmerc", "codbdi", "currency", "fatcot", "open", "high", "low", "average", "close", "bid", "ask", "trades", "quantity", "volume", "import_id", "line"}}
	for _, o := range items {
		t.Rows = append(t.Rows, []string{o.TradeDate.String(), o.CodNeg, o.TpMerc, o.CodBDI, o.ModRef, fmt.Sprint(o.FatCot),
			o.Open.String(), o.High.String(), o.Low.String(), o.Average.String(), o.Close.String(), o.Bid.String(), o.Ask.String(),
			fmt.Sprint(o.Trades), fmt.Sprint(o.Quantity), o.Volume.String(), fmt.Sprint(o.ImportID), fmt.Sprint(o.Line)})
	}
	return t
}

// Adjusted renders the event-adjusted series.
func Adjusted(items []events.AdjustedRow) Table {
	t := Table{Header: []string{"date", "codneg", "codbdi", "currency", "fatcot", "close", "factor", "adj_open", "adj_high", "adj_low", "adj_average", "adj_close", "adj_bid", "adj_ask", "quantity", "adj_quantity", "volume", "adjustable"}}
	for _, r := range items {
		t.Rows = append(t.Rows, []string{r.TradeDate.String(), r.CodNeg, r.CodBDI, r.ModRef, fmt.Sprint(r.FatCot), r.Close.String(), r.Factor,
			ps(r.AdjOpen), ps(r.AdjHigh), ps(r.AdjLow), ps(r.AdjAverage), ps(r.AdjClose), ps(r.AdjBid), ps(r.AdjAsk),
			fmt.Sprint(r.Quantity), pi(r.AdjQuantity), r.Volume.String(), strconv.FormatBool(r.Adjustable)})
	}
	return t
}

// Events renders corporate events.
func Events(items []events.Event) Table {
	t := Table{Header: []string{"id", "isin", "type", "status", "approval_date", "com_date", "ex_date", "ex_date_derived", "payment_date", "value", "currency", "factor_num", "factor_den", "source", "document_id", "line_no", "supersedes_id", "superseded_by", "reason"}}
	for _, e := range items {
		t.Rows = append(t.Rows, []string{fmt.Sprint(e.ID), e.ISIN, e.Type, e.Status, dateStr(e.ApprovalDate), dateStr(e.ComDate), dateStr(e.ExDate),
			strconv.FormatBool(e.ExDateDerived), dateStr(e.PaymentDate), e.ValueText, e.Currency, pi(e.FactorNum), pi(e.FactorDen), e.Source,
			pi(e.DocumentID), pi(e.LineNo), pi(e.SupersedesID), pi(e.SupersededBy), e.Reason})
	}
	return t
}

// Latest renders last quotes.
func Latest(items []query.LatestQuote) Table {
	t := Table{Header: []string{"codneg", "tpmerc", "codbdi", "name", "date", "close", "currency", "fatcot", "volume"}}
	for _, q := range items {
		t.Rows = append(t.Rows, []string{q.Instrument.CodNeg, q.Instrument.TpMerc, q.Instrument.CodBDI, q.Latest.NomRes, q.Latest.TradeDate.String(),
			q.Latest.Close.String(), q.Latest.ModRef, fmt.Sprint(q.Latest.FatCot), q.Latest.Volume.String()})
	}
	return t
}

// Rolling renders per-day indicator rows; one sma/ema column pair per window.
func Rolling(rows []indicators.Row, windows []int) Table {
	h := []string{"date", "close", "return", "log_return", "cumulative_return", "drawdown", "volatility"}
	for _, w := range windows {
		h = append(h, fmt.Sprintf("sma_%d", w), fmt.Sprintf("ema_%d", w))
	}
	t := Table{Header: h}
	for _, r := range rows {
		row := []string{r.Date.String(), f(r.Close), pf(r.Return), pf(r.LogReturn), f(r.Cumulative), f(r.Drawdown), pf(r.Volatility)}
		for _, w := range windows {
			sma, ema := r.Average(w)
			row = append(row, pf(sma), pf(ema))
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

// Signals renders dated conditions.
func Signals(items []signals.Signal) Table {
	t := Table{Header: []string{"name", "value", "unit", "as_of", "window", "source"}}
	for _, s := range items {
		t.Rows = append(t.Rows, []string{s.Name, f(s.Value), s.Unit, s.AsOf.String(), s.Window, s.Source})
	}
	return t
}

func dateStr(d interface {
	IsZero() bool
	String() string
}) string {
	if d.IsZero() {
		return ""
	}
	return d.String()
}

// Screen renders the rows of a screen: identity, as_of and one column per
// signal. A signal the instrument does not have is an empty cell, not zero.
func Screen(res *screen.Result) Table {
	t := Table{Header: append([]string{"codneg", "codbdi", "isin", "name", "as_of"}, res.Columns...)}
	for _, r := range res.Rows {
		row := []string{r.CodNeg, r.CodBDI, r.ISIN, r.Name, r.AsOf.String()}
		for _, c := range res.Columns {
			if v, ok := r.Signals[c]; ok {
				row = append(row, f(v.Value))
			} else {
				row = append(row, "")
			}
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}
