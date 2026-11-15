# Go package (`pkg/didi`)

**Language:** [Português](../pt/go-package.md) · English

The `github.com/phbpx/didi/pkg/didi` package lets you use Didi's core inside your own Go program, in the same process, without starting a server or calling the binary. It offers the same operations and the same result types as the command line, the MCP server and the HTTP API. This page is for people who write Go; for other languages, use the [HTTP API](http-api.md).

## What it is for

- **Market base: read-only.** Quotes, corporate events, indicators, signals, screening, benchmarks and real return can be queried. Importing files, updating events and resolving conflicts remain the job of the [command line](cli.md).
- **Portfolio: read and write.** A program in the same process can record, cancel and import movements, as well as query positions, distributions (proventos) and performance.

As everywhere in Didi, the package returns facts and derived statistics, with the caveats in the `Notes` field of each result. It recommends nothing ([ADR-0001](../design/adr/0001-recomendacoes.md) (in Portuguese)).

## Installation

```sh
go get github.com/phbpx/didi
```

```go
import "github.com/phbpx/didi/pkg/didi"
```

The package follows the module's semantic version from v0.4.0 on; incompatible changes bump the major version. Import only `pkg/didi`: the packages under `internal/` are not public API, and every type you need is re-exported.

## Opening and closing

```go
c, err := didi.Open("")
if err != nil {
	return err
}
defer c.Close()
```

`Open(dir)` opens a data directory and returns a `*Client`. The directory is resolved in this order:

1. the `dir` argument, if it is not empty;
2. the `DIDI_HOME` environment variable;
3. `~/.didi`.

On open, the database schema is migrated if necessary, as the command line does. `Close()` releases the database. `Dir()` reports the directory in use.

Every query method takes a `context.Context` and returns a pointer to the result and an `error`.

## Basic types

| Type | What it is |
|---|---|
| `Date` | A calendar day, with the fields `Year`, `Month` and `Day`. The zero value means "not set" (use `IsZero()`); in parameters, a zero date leaves the bound open or uses the default. `String()` returns `YYYY-MM-DD`. Create one with `ParseDate`. |
| `Cents` | A money value with exactly two decimal places, stored as an integer number of cents: `didi.Cents(3650)` is 36.50. `String()` returns `"36.50"`. The currency comes in a separate field. |

Derived statistics (returns, volatility, ratios) are `float64` fractions: `0.0812` is 8.12%. Pointer fields (`*float64`, `*Cents`, `*string`) are `nil` when the value does not exist, for example a moving average before its window is complete.

## Exported types

The package's types are aliases of the internal types, so you never need to import `internal/`. The fields and their JSON tags are the same ones described in [HTTP API](http-api.md). Some nested types (for example, the one for closed positions in `PositionsResult.Closed`) have no alias of their own: reach them through the fields, with type inference.

| Area | Types |
|---|---|
| Basic | `Date`, `Cents` |
| Instruments and quotes | `InstrumentFilter`, `Instrument`, `Observation`, `SearchParams`, `SearchResult`, `HistoryParams`, `HistoryPage`, `LatestResult`, `CoverageParams`, `CoverageResult`, `ImportsParams`, `ImportsResult`, `Status` |
| Events and adjusted series | `Event`, `EventsParams`, `EventsResult`, `EventsCoverage`, `AdjustParams`, `AdjustedPage`, `AdjustedRow` |
| Indicators | `IndicatorParams`, `IndicatorsResult`, `Summary`, `RollingRow` |
| Signals | `SignalsParams`, `SignalsResult`, `Signal` |
| Screening | `ScreenParams`, `ScreenResult`, `ScreenCriterion`, `ScreenOrder`, `ScreenRow`, `ScreenUniverse`, `ScreenNotEvaluated` |
| Benchmarks and real return | `CompareParams`, `Comparison`, `SeriesCoverage`, `RealParams`, `RealReturn` |
| Portfolio: book | `Portfolio`, `PortfoliosResult`, `PortfolioSummary`, `Movement`, `NewMovement`, `MovementsParams`, `MovementsResult`, `ImportParams`, `CSVImportResult` |
| Portfolio: derived | `PositionsParams`, `PositionsResult`, `Position`, `StatementParams`, `StatementResult`, `IncomeParams`, `IncomeResult`, `IncomeItem`, `PerformanceParams`, `PerformanceResult`, `PerformanceRow`, `Flow`, `SalesParams`, `SalesResult`, `SaleItem`, `SalesMonth`, `SalesGroup`, `AssetClass`, `ClassesResult` |

Instrument filters use the field names of the B3 file: `CodNeg` (ticker), `TpMerc` (market type, for example `"010"` = cash market) and `CodBDI` (BDI code, B3's code for the kind of instrument/lot, for example `"02"` = round lot).

### Constants

| Group | Constants | Values |
|---|---|---|
| Movement types | `MovementBuy`, `MovementSell`, `MovementSubscription`, `MovementTransferIn`, `MovementTransferOut`, `MovementFractionSale`, `MovementIncomeReceived`, `MovementDeposit`, `MovementWithdrawal` | `compra`, `venda`, `subscricao`, `transferencia_entrada`, `transferencia_saida`, `venda_fracao`, `provento_recebido`, `aporte`, `retirada` |
| Performance cash mode | `CashModeImplicit`, `CashModeNone` | `implicit`, `none` |
| Import format | `ImportFormatDidi`, `ImportFormatB3` | `didi`, `b3` |
| Asset classes | `ClassAcao`, `ClassUnit`, `ClassBDR`, `ClassFII`, `ClassFiagro`, `ClassETF`, `ClassCota`, `ClassDireito`, `ClassRecibo`, `ClassBonus`, `ClassUnknown` | `acao`, `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota`, `direito`, `recibo`, `bonus`, `desconhecida` |

## Functions

| Signature | Description |
|---|---|
| `func Open(dir string) (*Client, error)` | Opens the data directory (`""` = `$DIDI_HOME` or `~/.didi`). |
| `func ParseDate(s string) (Date, error)` | Parses a date in `YYYY-MM-DD` or `YYYYMMDD`. |
| `func ParseScreenCriterion(text string) (ScreenCriterion, error)` | Parses a screening criterion such as `"return_252d>=0.05"`: a signal, an operator (`>=`, `<=`, `>`, `<`, `=`) and a number. Validates the signal name. |
| `func ParseScreenOrder(text string) (*ScreenOrder, error)` | Parses `"signal:asc"` or `"signal:desc"`. Empty text returns `nil`, which means alphabetical order by ticker. |

## `Client` methods: reading

### Base and instruments

| Signature | Description |
|---|---|
| `func (c *Client) Close() error` | Releases the database. |
| `func (c *Client) Dir() string` | Data directory in use. |
| `func (c *Client) Revision(ctx context.Context) (int64, error)` | Current base revision: the counter that goes up on every change. |
| `func (c *Client) Status(ctx context.Context) (*Status, error)` | Summary of the base: coverage, staleness, imports, open conflicts. |
| `func (c *Client) SearchInstruments(ctx context.Context, p SearchParams) (*SearchResult, error)` | Searches instruments by ticker (prefix), name (substring) or exact ISIN; with `GroupBy`, aggregates. |
| `func (c *Client) History(ctx context.Context, p HistoryParams) (*HistoryPage, error)` | Raw daily series (nominal prices), paginated. |
| `func (c *Client) Latest(ctx context.Context, codnegs []string, f InstrumentFilter) (*LatestResult, error)` | Latest observation of each ticker; the missing ones come in `NotFound`. |
| `func (c *Client) Coverage(ctx context.Context, p CoverageParams) (*CoverageResult, error)` | What the quotes base contains, by year or month. |
| `func (c *Client) Imports(ctx context.Context, p ImportsParams) (*ImportsResult, error)` | Import history. |

### Events and adjusted series

| Signature | Description |
|---|---|
| `func (c *Client) Events(ctx context.Context, p EventsParams) (*EventsResult, error)` | Lists corporate events by ticker or ISIN; by default, confirmed and proposed ones. |
| `func (c *Client) EventsCoverage(ctx context.Context) (*EventsCoverage, error)` | What the events base contains, including the known gaps (`KnownGaps`). |
| `func (c *Client) Adjusted(ctx context.Context, p AdjustParams) (*AdjustedPage, error)` | Series adjusted for events, paginated; `Mode` is `"all"` (default) or `"stock"`. |

### Analytics

| Signature | Description |
|---|---|
| `func (c *Client) Indicators(ctx context.Context, p IndicatorParams) (*IndicatorsResult, error)` | Return, CAGR, volatility, drawdown and moving averages; with `Rolling`, the daily rows. |
| `func (c *Client) Signals(ctx context.Context, p SignalsParams) (*SignalsResult, error)` | Factual, dated conditions of an instrument. |
| `func (c *Client) Screen(ctx context.Context, p ScreenParams) (*ScreenResult, error)` | Instruments whose signals meet the caller's criteria; declares the universe and counts the ones not evaluated. It does not select or recommend. |
| `func (c *Client) Compare(ctx context.Context, p CompareParams) (*Comparison, error)` | Instrument against benchmark (`CDI`, the Brazilian interbank deposit rate, `SELIC` or a ticker such as `BOVA11`) on the dates in common. |
| `func (c *Client) RatesCoverage(ctx context.Context) ([]SeriesCoverage, error)` | Reference series (CDI, SELIC, IPCA, the official consumer price index) present in the base. |
| `func (c *Client) RealReturn(ctx context.Context, p RealParams) (*RealReturn, error)` | Nominal return deflated by the IPCA in whole months, clipped to the last published month. |

`Screen` keeps in memory the signals computed for one revision and one day; later screenings on the same `Client` reuse that work.

### Portfolio

| Signature | Description |
|---|---|
| `func (c *Client) PortfolioSummary(ctx context.Context) (*PortfolioSummary, error)` | Counts and dates of the book (portfolios, movements); never amounts. |
| `func (c *Client) Portfolios(ctx context.Context) (*PortfoliosResult, error)` | Lists the portfolios. |
| `func (c *Client) Movements(ctx context.Context, p MovementsParams) (*MovementsResult, error)` | Movements as they were recorded; `All` includes the canceled ones. |
| `func (c *Client) PortfolioPositions(ctx context.Context, p PositionsParams) (*PositionsResult, error)` | Positions, average cost, market value and cash on a date. |
| `func (c *Client) PortfolioStatement(ctx context.Context, p StatementParams) (*StatementResult, error)` | Chronological statement with a running cash balance. |
| `func (c *Client) PortfolioIncome(ctx context.Context, p IncomeParams) (*IncomeResult, error)` | Estimated and recorded distributions. |
| `func (c *Client) PortfolioPerformance(ctx context.Context, p PerformanceParams) (*PerformanceResult, error)` | TWR, MWR, risk and the components of the result; optionally against a benchmark and deflated by the IPCA. |
| `func (c *Client) PortfolioSales(ctx context.Context, p SalesParams) (*SalesResult, error)` | Sales by month and class, with the realized result. Input for tax work, not a tax computation. |
| `func (c *Client) PortfolioClasses(ctx context.Context, portfolioName string) (*ClassesResult, error)` | Class of each ISIN in the book, by rule or by override. |
| `func (c *Client) AssetClassOf(ctx context.Context, tickerOrISIN string) (*AssetClass, error)` | Class of an instrument. |

In the portfolio parameters, an empty `Portfolio` field means the `principal` (main) portfolio.

## `Client` methods: writing

Only the portfolio can be written through this package. These methods change the base; an effective change bumps the revision.

| Signature | Description |
|---|---|
| `func (c *Client) CreatePortfolio(ctx context.Context, name, description string) (*Portfolio, error)` | Creates a named portfolio. The `principal` portfolio is created on its own on first use. |
| `func (c *Client) AddMovement(ctx context.Context, n NewMovement) (*Movement, error)` | Records a movement. The whole book is recomputed inside the transaction: a movement that would break it (a sale above the position, on any date) is refused and nothing is written. |
| `func (c *Client) CancelMovement(ctx context.Context, id int64, reason string) error` | Cancels a movement, with a reason. Nothing is deleted. |
| `func (c *Client) ImportPortfolio(ctx context.Context, p ImportParams) (*CSVImportResult, error)` | Imports movements from a CSV in the Didi format or from a statement from B3's Área do Investidor (`ImportFormatB3`; "Negociação" (trading) or "Movimentação" (account activity), recognized by the header). Atomic; reimporting the same file duplicates nothing. |
| `func (c *Client) ImportPortfolioCSV(ctx context.Context, portfolioName, path, reason string) (*CSVImportResult, error)` | Shortcut to import a CSV in the Didi format. |
| `func (c *Client) SetAssetClass(ctx context.Context, tickerOrISIN, class, note string) (*AssetClass, error)` | Pins the class of an instrument. |
| `func (c *Client) UnsetAssetClass(ctx context.Context, tickerOrISIN string) (*AssetClass, error)` | Removes the override and returns the class the rule gives. |

In `NewMovement`, identify the instrument by `ISIN` or by `CodNeg` (the ticker is converted into the ISIN it had in the base on the trade date). A snippet that records a buy and reads the positions:

```go
date, err := didi.ParseDate("2024-03-05")
if err != nil {
	log.Fatal(err)
}

// 100 PETR4 at R$ 36.50, with R$ 4.90 in fees. Cents counts cents.
m, err := c.AddMovement(ctx, didi.NewMovement{
	Type:      didi.MovementBuy,
	TradeDate: date,
	CodNeg:    "PETR4",
	Quantity:  100,
	Price:     didi.Cents(3650),
	Fees:      didi.Cents(490),
})
if err != nil {
	log.Fatal(err) // nothing was written
}
fmt.Printf("movement #%d recorded\n", m.ID)

pos, err := c.PortfolioPositions(ctx, didi.PositionsParams{})
switch {
case errors.Is(err, didi.ErrNoPortfolio):
	log.Fatal("no such portfolio")
case err != nil:
	log.Fatal(err)
}
for _, p := range pos.Positions {
	fmt.Printf("%s  %d units  cost %s  average cost %s\n", p.CodNeg, p.Quantity, p.Cost, p.AveragePrice)
}
for _, w := range pos.Warnings {
	fmt.Println("warning:", w)
}
```

Portfolio results declare estimates and assumptions (`Estimated`, `Implicit`, `FeesInformed`, `StaleDays`, `Warnings`). If your program shows these numbers to someone, show those marks too. The model is in [Portfolio](portfolio.md).

## Pagination

`SearchInstruments`, `History`, `Adjusted` and `Screen` return `NextCursor`. While it is not empty, repeat the call with the same parameters and `Cursor` set to the value you received. `Events` paginates with `AfterID`/`NextAfterID` and `Imports` with `BeforeID`/`NextBeforeID`.

A cursor is valid for the revision in which it was issued. If the base changes in the middle of pagination, the next call returns `ErrRevisionChanged`: start over.

| Method | Default `Limit` | Cap |
|---|---|---|
| `SearchInstruments`, `Imports` | 50 | 500 |
| `History`, `Adjusted` | 500 | 5000 |
| `Events` | 200 | 5000 |
| `Screen` | 25 | 100 |

## Errors worth handling

Compare with `errors.Is`.

| Error | Meaning | What to do |
|---|---|---|
| `ErrRevisionChanged` | The base changed since the cursor was issued. | Start the query over without a cursor. |
| `ErrBadCursor` | The cursor is invalid. | Fix the call. |
| `ErrAmbiguous` | The ticker matches more than one series. | Pass `CodBDI`. |
| `ErrNoData` | There are no observations in the requested window. | Check the coverage (`Coverage`). |
| `ErrUnadjustable` | With `Strict`, the series has stretches that cannot be adjusted. The page returned along with the error lists the stretches in `Unadjustable`. | Call without `Strict` or handle the stretches. |
| `ErrNoPortfolio` | There is no portfolio with that name. | Create the portfolio or fix the name. |
| `ErrNoMovements` | The portfolio has no active movements. | Treat it as an empty portfolio. |
| `ErrNoBenchmarkDates` | Fewer than two dates in common between the asset and the benchmark. | Widen the window or check the benchmark's coverage. |
| `ErrNoInflation` | The inflation series needed for the real return is missing. | Update the series with `didi rates update`. |

A ticker that is not in the base is not always an error: `History` and `Adjusted` return the page with an empty `Instruments`, and `Latest` lists the ticker in `NotFound`. `Indicators`, `Signals`, `Compare` and `RealReturn`, on the other hand, return an error. Before concluding that a piece of data does not exist, query `Coverage` and `EventsCoverage`: the base contains only what was imported.

## Example: adjusted series and indicators

The program opens the base, walks the adjusted series of a ticker page by page and computes the indicators for the same window.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/phbpx/didi/pkg/didi"
)

func main() {
	ctx := context.Background()

	c, err := didi.Open("") // "" = $DIDI_HOME or ~/.didi
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	from, err := didi.ParseDate("2024-01-01")
	if err != nil {
		log.Fatal(err)
	}

	// Series adjusted for events, one page at a time.
	p := didi.AdjustParams{CodNeg: "PETR4", CodBDI: "02", From: from, Limit: 1000}
	for {
		page, err := c.Adjusted(ctx, p)
		if errors.Is(err, didi.ErrRevisionChanged) {
			log.Fatal("the base changed during pagination; start the query over")
		}
		if err != nil {
			log.Fatal(err)
		}
		if len(page.Instruments) == 0 {
			log.Fatalf("%s is not in the base (revision %d)", p.CodNeg, page.Revision)
		}
		for _, row := range page.Items {
			if !row.Adjustable {
				fmt.Printf("%s  close %s  (unadjustable stretch)\n", row.TradeDate, row.Close)
				continue
			}
			fmt.Printf("%s  close %s  adjusted %s  factor %s\n", row.TradeDate, row.Close, *row.AdjClose, row.Factor)
		}
		if page.NextCursor == "" {
			fmt.Printf("%d event(s) applied, revision %d\n", len(page.EventsUsed), page.Revision)
			break
		}
		p.Cursor = page.NextCursor
	}

	// Indicators over the same window (adjusted source by default).
	ind, err := c.Indicators(ctx, didi.IndicatorParams{CodNeg: "PETR4", CodBDI: "02", From: from})
	switch {
	case errors.Is(err, didi.ErrAmbiguous):
		log.Fatal("the ticker has more than one series; pass CodBDI")
	case errors.Is(err, didi.ErrNoData):
		log.Fatal("no observations in the requested window")
	case err != nil:
		log.Fatal(err)
	}
	s := ind.Summary
	fmt.Printf("%s → %s: return %+.2f%%, CAGR %+.2f%% p.a., volatility %.2f%% p.a., max drawdown %.2f%%\n",
		s.From, s.To, s.TotalReturn*100, s.CAGR*100, s.Volatility*100, s.MaxDrawdown*100)
	if ind.Clipped {
		fmt.Println("window clipped:", ind.ClipReason)
	}
	for _, n := range ind.Notes {
		fmt.Println("note:", n)
	}
}
```

Points to note:

- `row.AdjClose` is a pointer: it exists only when `row.Adjustable` is true.
- `ind.Clipped` warns that an earlier stretch of the window could not be adjusted and was left out, and `ClipReason` says why. A window that merely starts before the base does not count as clipping: compare `ind.Requested` with `ind.Covered`.
- The notes (`Notes`) say what the number is and what it is not; carry them through to whoever reads the result.

## Example: screening

The program builds two criteria from text, asks for ordering by one signal and prints the rows. The thresholds used are only an illustration: the criteria always belong to the caller, and Didi ships none ([PRD-F12](../design/PRD-F12-TRIAGEM.md) (in Portuguese)).

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/phbpx/didi/pkg/didi"
)

func main() {
	ctx := context.Background()

	c, err := didi.Open("")
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	// The criteria are yours: the thresholds below are only an example.
	var criteria []didi.ScreenCriterion
	for _, text := range []string{"median_volume_21d>=1000000", "distance_from_52w_high>=-0.10"} {
		crit, err := didi.ParseScreenCriterion(text)
		if err != nil {
			log.Fatal(err)
		}
		criteria = append(criteria, crit)
	}
	order, err := didi.ParseScreenOrder("return_252d:desc")
	if err != nil {
		log.Fatal(err)
	}

	res, err := c.Screen(ctx, didi.ScreenParams{Criteria: criteria, Order: order, Limit: 50})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(res.Summary)
	for _, row := range res.Rows {
		fmt.Printf("%-8s %-14s as of %s", row.CodNeg, row.Name, row.AsOf)
		for _, col := range res.Columns {
			if v, ok := row.Signals[col]; ok {
				fmt.Printf("  %s=%.4f (%s)", col, v.Value, v.Unit)
			}
		}
		fmt.Println()
	}
	for _, ne := range res.NotEvaluated {
		fmt.Printf("not evaluated: %d — %s (e.g. %s)\n", ne.Count, ne.Reason, ne.Example)
	}
	if res.NextCursor != "" {
		fmt.Println("there are more rows; repeat the call with Cursor =", res.NextCursor)
	}
}
```

Points to note:

- Without `CodBDI`, `TpMerc` and `MaxStaleDays`, the universe is the round lot (`"02"`) of the cash market (`"010"`), without the instruments whose last observation is more than 5 weekdays away from the last trading day in the base. `res.Universe` declares what was actually examined.
- `res.Summary` is a sentence ready to repeat to whoever reads the result: what was examined, how many meet the criteria and how many could not be evaluated.
- The instruments in `res.NotEvaluated` neither meet nor fail the criteria; they lack some signal that is needed.
- The accepted signal names are listed in [Signals and screening](signals-and-screening.md) and in the help of `didi screen -h`.

## See also

- [HTTP API](http-api.md)
- [Command-line reference](cli.md)
- [Portfolio](portfolio.md)
- [Signals and screening](signals-and-screening.md)
- [Architecture](architecture.md)
