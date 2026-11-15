# Indicators, benchmarks and real return

**Language:** [Português](../pt/analytics.md) · English

This page covers the statistics Didi derives from the price series: return and risk indicators (`didi indicators`), Banco Central reference series (`didi rates`), comparison of an asset with a benchmark (`didi compare`) and return deflated by inflation (`didi real`). It is for anyone who wants to know exactly what each number means, which series it was computed on and which stretch of dates it covers.

Everything here is a **derived statistic**: computed on the spot, never stored in the base (the local database), and subject to change when the base or the events change (the `revision` field identifies the state used). Nothing is a recommendation ([ADR-0001](../design/adr/0001-recomendacoes.md), in Portuguese).

## Indicators: `didi indicators`

```sh
didi indicators PETR4 --from 2023-01-01
didi indicators PETR4 --from 2023-01-01 --source raw
didi indicators PETR4 --from 2023-01-01 --rolling --windows 21,200
didi --json indicators PETR4 --from 2023-01-01
```

### What is computed

Over the closes of the chosen series, in the requested window:

| Field (JSON, in `summary`) | Meaning |
| --- | --- |
| `from`, `to`, `observations` | First and last date actually used and number of observations. |
| `first_close`, `last_close` | Initial and final close of the series used. |
| `total_return` | Last close ÷ first − 1. |
| `cagr` | Compound annual growth rate. |
| `volatility` | Annualized volatility. |
| `max_drawdown`, `max_drawdown_peak`, `max_drawdown_trough` | Largest drop from a peak to a trough, as a negative fraction, with the two dates. |
| `high`, `high_date`, `low`, `low_date` | Highest and lowest close of the window. |
| `best_day`, `best_day_date`, `worst_day`, `worst_day_date` | Highest and lowest simple daily return. |

In the JSON, returns and rates are fractions (`0.05` is 5%); the text output shows them as percentages.

### Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--from` | first observation | First date, inclusive. |
| `--to` | last observation | Last date, inclusive. |
| `--source` | `adjusted` | Series used: `adjusted` (adjusted for events) or `raw` (prices as traded). |
| `--mode` | `all` | Adjustment mode when the series is adjusted: `all` or `stock`. |
| `--rolling` | off | Prints the daily rows (SMA/EMA, rolling volatility, drawdown). |
| `--windows` | `21,50,200` | Moving-average windows, in observations. |
| `--vol-window` | `21` | Rolling-volatility window, in observations. |
| `--bdi` | | BDI code filter (the classification of the instrument in B3's daily bulletin; `02` is the round lot). Required when the ticker has more than one series. |
| `--market` | | Market type filter (`TPMERC`). |

### Which series

By default, the indicators use the **adjusted series**: prices corrected backward by the confirmed corporate events (see [Corporate events](events.md)).

- `--mode all` (default) applies quantity events (splits, reverse splits, bonus issues) **and** cash distributions (proventos), at their gross amount. The `total_return` then approximates a return of price plus distributions before tax and with no reinvestment. **It is not net total return.**
- `--mode stock` applies only the quantity events. The return is that of the price, without the artificial jumps of a split.
- `--source raw` uses the prices as traded, with no adjustment at all. A split shows up as a drop.

Events with status `proposto` (proposed) do not enter the adjustment until they are confirmed.

### Conventions

- **CAGR** uses calendar years: the number of calendar days between the first and the last date, divided by 365.25.
- **Volatility** is the sample standard deviation of the daily log returns, annualized by √252.
- **Drawdown** is the close divided by the highest close seen up to that day, minus 1. It is always zero or negative. The `max_drawdown` is the lowest value of that series in the window.
- **Best and worst day** are simple daily returns (close ÷ previous close − 1).
- **Windows** count observations (trading days with data in the base), not calendar days.

### The daily rows (`--rolling`)

With `--rolling`, the answer includes one row per observation:

| Field | Meaning |
| --- | --- |
| `date`, `close` | Date and close of the series used. |
| `return`, `log_return` | Simple and log daily return. |
| `cumulative_return` | Close ÷ first close − 1. |
| `drawdown` | Drop relative to the running peak. |
| `volatility` | Annualized rolling volatility, over the `--vol-window` window. |
| `averages` | For each window in `--windows`: `sma` (simple moving average) and `ema` (exponential moving average, seeded with the first SMA, with factor 2 ÷ (N + 1)). |

A field is absent while its window has not accumulated enough observations. `--csv` for indicators requires `--rolling` (the summary is a single record; use `--json`), and the columns are `date`, `close`, `return`, `log_return`, `cumulative_return`, `drawdown`, `volatility` and a pair `sma_N`, `ema_N` per window.

### `covered`, `clipped` and `events_used`

The answer declares what was actually used. Read these fields before the number:

| Field | Meaning |
| --- | --- |
| `source`, `mode` | The series and the adjustment mode used. |
| `requested` | The window you asked for (`from`, `to`). |
| `covered` | The stretch actually used: the first and the last observation that went into the calculation. If you ask from 2015 and the base starts in 2021, `covered.from` is in 2021. |
| `clipped`, `clip_reason` | `clipped` is true when, in the adjusted series, an older stretch of the window could not be adjusted. The indicators then cover only the most recent adjustable stretch, and `clip_reason` says how many observations were left out and where the calculation starts. |
| `unadjustable` | The stretches that could not be adjusted. |
| `events_used` | How many confirmed events went into the adjustment. With `--source raw`, it is zero. |
| `revision` | The base revision. |
| `notes` | The warnings that accompany every answer. |

`clipped` being false does not mean the requested window was served in full: always compare `requested` with `covered`.

Illustrative output (values made up):

```
PETR4/010/02  PETROBRAS · source adjusted (mode all, 14 event(s)) · revision 128
covered       2023-01-02 → 2026-11-13 · 965 observations
price         18.412300 → 38.420000
total return  +108.67%   CAGR +20.98% a.a.
volatility    27.40% a.a. (daily log returns × √252)
max drawdown  -19.85% (2024-02-19 → 2024-06-14)
high / low    41.050000 (2026-08-04) / 17.903100 (2023-03-23)
best / worst  +6.12% (2023-05-16) / -9.31% (2024-03-08)
derived statistics; not net total return — see --json notes
```

The initial price has many decimal places because it is an adjusted price, not the price traded on that day.

### Other ports

| Port | How |
| --- | --- |
| MCP | tool `get_indicators` (`codneg`, `tpmerc`, `codbdi`, `from`, `to`, `source`, `mode`, `rolling`, `windows`, `vol_window`) — see [MCP server](mcp.md) |
| HTTP | `GET /v1/indicators` (`codneg` required, `tpmerc`, `codbdi`, `from`, `to`, `source`, `mode`, `rolling`, `windows`, `vol_window`) — see [HTTP API](http-api.md) |
| Go | `Client.Indicators(ctx, didi.IndicatorParams{CodNeg: "PETR4"})` — see [Go package](go-package.md) |

The reasoning behind these choices is in [PRD-F7](../design/PRD-F7-INTEGRACAO.md) (in Portuguese).

## Reference series: `didi rates`

To compare with fixed income and discount inflation, Didi keeps three series from the SGS (Sistema Gerenciador de Séries Temporais, the time series management system), the Banco Central's open data API:

| Series | SGS code | What it is |
| --- | --- | --- |
| `CDI` | 12 | Daily CDI rate, in % per day. The CDI (the Brazilian interbank deposit rate) is the rate on loans between banks, the usual reference for fixed income. |
| `SELIC` | 11 | Daily Selic rate, in % per day. |
| `IPCA` | 433 | Monthly IPCA, in % per month. It is the official consumer price index. |

### `didi rates update`

```sh
didi rates update
didi rates update --series CDI,SELIC,IPCA
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--series` | `CDI,IPCA` | Series to update, separated by commas: `CDI`, `SELIC`, `IPCA`. |

The command accesses the network. The first time, it fetches each series from January 1, 2021; after that, from the last stored point, with one week of overlap. Reimporting is harmless: equal points count as `unchanged`, and a response identical to one already imported comes out as `noop`. If the Banco Central publishes a different value for a date already stored, the existing value is kept and the divergence is counted in `conflicts`.

`SELIC` is not in the default: to use it as a benchmark, ask for it in `--series`.

`didi update --rates` performs the same update of `CDI` and `IPCA` along with the quote update routine.

Illustrative output:

```
completed CDI: 1472 points · 1472 added · 0 unchanged · 0 conflicts · 2021-01-04 → 2026-11-13 · revision 129
completed IPCA: 70 points · 70 added · 0 unchanged · 0 conflicts · 2021-01-01 → 2026-10-01 · revision 130
```

### `didi rates coverage`

```sh
didi rates coverage
```

Shows, per series, the first and the last date and the number of points. Illustrative output:

```
CDI    2021-01-04 → 2026-11-13 · 1472 points
IPCA   2021-01-01 → 2026-10-01 · 70 points
```

The monthly IPCA point is dated on the first day of the month it refers to. The same coverage appears in `GET /v1/rates`, in the `reference_series` block of the MCP tool `get_coverage` and in `Client.RatesCoverage(ctx)`.

## Asset against benchmark: `didi compare`

```sh
didi compare PETR4 --from 2023-01-01
didi compare PETR4 --benchmark CDI --from 2023-01-01
didi compare ITUB4 --benchmark SMAL11 --from 2024-01-01 --to 2025-12-31
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--benchmark` | `BOVA11` | `CDI`, `SELIC` or a ticker from the base (`BOVA11` ≈ Ibovespa, `SMAL11`, `IVVB11`). |
| `--from` | | First date, inclusive. |
| `--to` | | Last date, inclusive. |
| `--source` | `adjusted` | Asset leg: `adjusted` or `raw`. |
| `--bdi` | | BDI filter for the asset. |
| `--market` | | Market type filter for the asset. |

### Common dates

The two legs are aligned **only on the dates on which both have a value**; nothing is interpolated. `observations` is the number of common dates, and `from`/`to` are the effective window, which can be shorter than the one requested. The statistics of both legs are computed over that same set of dates. With fewer than two common dates, the command returns an error.

### The benchmarks

**CDI and SELIC** come in as a **cumulative index** of the Banco Central's daily rates: each day's index is the product of (1 + rate ÷ 100) over all the days of the window up to it. It is a gross rate, with no tax. If the series is not in the base, the command asks for `didi rates update`.

**Market indices** come in through **ETFs from the base itself, declared as proxies**. Didi does not fetch the official index series; it uses the fund that tracks it, always through that fund's adjusted series:

| Ticker | Represents |
| --- | --- |
| `BOVA11` (default) | Ibovespa |
| `SMAL11` | Small Cap Index |
| `IVVB11` | S&P 500 in reais |
| `DIVO11` | Dividend Index |

An ETF differs from the official index by the fund's fees, by its internal reinvestment of dividends and by its tracking error. The answer says so in the `benchmark.describes` field, and the text output repeats it on the `benchmark:` line.

Any other ticker in the base also works as a benchmark (one asset against another); in that case there is no `describes`. The ETF has to be in the base for the period, of course.

### The statistics

| Field | Meaning |
| --- | --- |
| `asset`, `benchmark` | Each leg: `name`, `kind` (`instrument` or `rate_index`), `source` (`adjusted`, `raw` or `rates`), `describes`, `events_used` and the `summary` with total return, CAGR, volatility and maximum drawdown, under the indicators' conventions. |
| `excess_return` | Total return of the asset minus that of the benchmark: a difference, in percentage points. |
| `relative_return` | (1 + asset return) ÷ (1 + benchmark return) − 1: the compounded version. |
| `excess_cagr` | CAGR of the asset minus CAGR of the benchmark. |
| `beta` | Covariance of the simple daily returns of the two legs ÷ variance of the benchmark's returns. |
| `correlation` | Pearson correlation of the simple daily returns. |

**Beta and correlation are not computed against a rate index.** A CDI or Selic index barely varies from one day to the next; its variance is noise, and beta and correlation against it mean nothing. In those cases the two fields come back as zero, and `notes` gains a warning saying so. Do not read the zero as "no correlation".

Illustrative output (values made up):

```
PETR4 vs CDI · 2023-01-02 → 2026-11-13 · 965 common dates · revision 130
benchmark: CDI accumulated from Banco Central daily rates
              PETR4 (adjusted)  CDI (rates)
total return  +108.67%          +52.31%
CAGR          +20.98%           +11.50%
volatility    27.40%            0.07%
max drawdown  -19.85%           0.00%
excess return +56.36 pp · relative +37.00% · excess CAGR +9.48 pp · beta 0.00 · correlation 0.00
aligned on common dates; facts, not recommendations (ADR-0001)
```

### Other ports

| Port | How |
| --- | --- |
| MCP | tool `compare_with_benchmark` (`codneg`, `tpmerc`, `codbdi`, `benchmark`, `from`, `to`, `source`) — see [MCP server](mcp.md) |
| HTTP | `GET /v1/compare` (`codneg` required, `tpmerc`, `codbdi`, `benchmark`, `from`, `to`, `source`) — see [HTTP API](http-api.md) |
| Go | `Client.Compare(ctx, didi.CompareParams{CodNeg: "PETR4", Benchmark: "CDI"})` — see [Go package](go-package.md) |

Comparing the portfolio with a benchmark uses the same conventions; see [Portfolio](portfolio.md).

## Real return: `didi real`

```sh
didi real PETR4 --from 2023-01-01
didi real PETR4 --from 2023-01-01 --to 2025-12-31 --source raw
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--from` | | First date, inclusive. |
| `--to` | | Last date, inclusive. |
| `--source` | `adjusted` | Nominal leg: `adjusted` or `raw`. |
| `--series` | `IPCA` | Deflator series. The IPCA is the inflation series available. |
| `--bdi` | | BDI filter. |
| `--market` | | Market type filter. |

### The calculation

```
real = (1 + nominal) ÷ (1 + accumulated inflation) − 1
```

The nominal leg is the total return of the adjusted series (`all` mode), unless you ask for `--source raw`. The numbers are gross: no tax and no reinvestment. The real CAGR uses the same calendar-year convention.

### Whole months

The IPCA is monthly, and Didi **does not interpolate within the month**. Inflation is accumulated over whole months: **from the month after that of `from` through the month of `to`**, inclusive.

- Window from January 15, 2024 to June 20, 2024: it accumulates February, March, April, May and June 2024 (5 months). January is not included; June is included in full.
- Window within a single month: zero inflation.

The `from` and `to` dates used in this rule are the effective ones, that is, the first and the last observation of the instrument in the requested window.

### How the window is clipped

The IPCA of a month is only published in the following month. When `to` falls in a month not yet published in the base, the **whole** window is clipped, not just the inflation:

1. `to` becomes the last day of the last published month (in practice, the last observation of the asset up to that day).
2. The nominal return is recomputed up to that date.
3. The answer comes with `clipped` true and `clip_reason` saying from where to where the window was clipped.

That way, nominal and inflation always cover the same period. The command returns an error if the IPCA is not in the base (run `didi rates update`), if the series has months missing inside the window or if the last published month is earlier than the start of the window.

### The answer

| Field | Meaning |
| --- | --- |
| `from`, `to` | The effective nominal window, already clipped. |
| `source` | The series of the nominal leg. |
| `nominal` | Nominal `total_return` and `cagr`. |
| `inflation` | `series`, `from_month` and `to_month` (first and last month accumulated), `months`, `accumulated` (accumulated inflation, a fraction) and `last_published` (last month in the base). |
| `real_total_return`, `real_cagr` | The real return and its annual rate. |
| `clipped`, `clip_reason` | Whether and why the window was clipped. |
| `revision`, `notes` | The base revision and the warnings. |

Illustrative output (values made up), with the window clipped:

```
PETR4  PETROBRAS · source adjusted · 2023-01-02 → 2026-10-30 · revision 130
CLIPPED: IPCA published through 2026-10; nominal window clipped from 2026-11-13 to 2026-10-30
nominal       +104.10%  (CAGR +20.49% a.a.)
inflation     +17.85%  IPCA, 45 whole month(s) 2023-02 → 2026-10 (published through 2026-10)
real          +73.19%  (CAGR +15.43% a.a.)
real = (1+nominal)/(1+inflation) − 1; gross, no tax, no reinvestment; not a recommendation (ADR-0001)
```

When you quote the result, quote the effective window, the number of months and the clipping along with it.

### Other ports

| Port | How |
| --- | --- |
| MCP | tool `get_real_return` (`codneg`, `tpmerc`, `codbdi`, `from`, `to`, `source`) — see [MCP server](mcp.md) |
| HTTP | `GET /v1/real` (`codneg` required, `tpmerc`, `codbdi`, `from`, `to`, `source`) — see [HTTP API](http-api.md) |
| Go | `Client.RealReturn(ctx, didi.RealParams{CodNeg: "PETR4"})` — see [Go package](go-package.md) |

The decisions about benchmarks and real return are in [PRD-F9](../design/PRD-F9-BENCHMARK.md) (in Portuguese).

## See also

- [Signals and screening](signals-and-screening.md)
- [Corporate events](events.md)
- [Portfolio](portfolio.md)
- [Data sources](data-sources.md)
- [MCP server for assistants](mcp.md)
