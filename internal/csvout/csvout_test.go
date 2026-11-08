package csvout_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/csvout"
	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/indicators"
	"github.com/phbpx/didi/internal/query"
	"github.com/phbpx/didi/internal/types/civil"
)

func TestDialects(t *testing.T) {
	adj := "41.300000"
	qty := int64(1234)
	rows := []events.AdjustedRow{{
		Observation: query.Observation{TradeDate: civil.Of(2026, 3, 2), CodNeg: "PETR4", CodBDI: "02", ModRef: "R$", FatCot: 1, Close: 4113, Quantity: 1234, Volume: 343424328200},
		Factor:      "0.8968114394", AdjClose: &adj, AdjQuantity: &qty, Adjustable: true,
	}}
	var en, br bytes.Buffer
	if err := csvout.Write(&en, csvout.Adjusted(rows), csvout.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := csvout.Write(&br, csvout.Adjusted(rows), csvout.Options{Locale: "br"}); err != nil {
		t.Fatal(err)
	}
	enLines := strings.Split(strings.TrimSpace(en.String()), "\n")
	if enLines[0] != "date,codneg,codbdi,currency,fatcot,close,factor,adj_open,adj_high,adj_low,adj_average,adj_close,adj_bid,adj_ask,quantity,adj_quantity,volume,adjustable" {
		t.Errorf("header: %s", enLines[0])
	}
	if !strings.HasPrefix(enLines[1], "2026-03-02,PETR4,02,R$,1,41.13,0.8968114394,,,,,41.300000,,,1234,1234,3434243282.00,true") {
		t.Errorf("en row: %s", enLines[1])
	}
	brLines := strings.Split(strings.TrimSpace(br.String()), "\r\n")
	if len(brLines) != 2 || !strings.Contains(brLines[1], "2026-03-02;PETR4;02;R$;1;41,13;0,8968114394;") || !strings.Contains(brLines[1], ";41,300000;") || !strings.Contains(brLines[1], ";3434243282,00;") {
		t.Errorf("br row: %q", brLines)
	}
	// Dates and tickers are not touched by the BR decimal swap.
	if strings.Contains(brLines[1], "2026,03") {
		t.Error("date mangled in br")
	}
}

func TestOtherTables(t *testing.T) {
	ev := events.Event{ID: 7, ISIN: "BRPETRACNPR6", Type: "dividendo", Status: "confirmado", ComDate: civil.Of(2025, 4, 16), ExDate: civil.Of(2025, 4, 17), ExDateDerived: true, ValueText: "0.70954522000", Currency: "R$", Source: "cvm_ipe"}
	tb := csvout.Events([]events.Event{ev})
	if len(tb.Rows) != 1 || tb.Rows[0][0] != "7" || tb.Rows[0][4] != "" || tb.Rows[0][7] != "true" || tb.Rows[0][9] != "0.70954522000" {
		t.Errorf("events row: %v", tb.Rows[0])
	}
	r := 0.01
	roll := []indicators.Row{{Date: civil.Of(2024, 1, 3), Close: 10.5, Return: &r, Averages: []indicators.MovingAverage{{Window: 21}}}}
	tr := csvout.Rolling(roll, []int{21})
	if strings.Join(tr.Header, ",") != "date,close,return,log_return,cumulative_return,drawdown,volatility,sma_21,ema_21" || tr.Rows[0][2] != "0.01" || tr.Rows[0][7] != "" {
		t.Errorf("rolling: %v %v", tr.Header, tr.Rows[0])
	}
	h := csvout.History([]query.Observation{{TradeDate: civil.Of(2024, 1, 2), CodNeg: "X", Close: 100}})
	if h.Rows[0][10] != "1.00" {
		t.Errorf("history close: %v", h.Rows[0])
	}
}
