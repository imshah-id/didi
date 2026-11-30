# HTTP API

**Language:** [Português](../pt/http-api.md) · English

`didi serve` exposes the local base as a read-only JSON API: the same queries as the command line and the MCP server, for programs in another process or another language. This page describes how to start the server, the response and error conventions, and each route with its parameters. If you write Go and want to use the base in the same process, see [Go package](go-package.md).

## Starting the server

```sh
didi serve
```

The server listens on `http://127.0.0.1:8777/v1` until interrupted (Ctrl+C). It reads the data directory given by `--data`, by `$DIDI_HOME` or, when neither is set, `~/.didi`.

| Flag | Default | Meaning |
|---|---|---|
| `--addr` | `127.0.0.1:8777` | Listen address. |
| `--allow-remote` | off | Allows an address that is not loopback. |
| `--no-portfolio` | off | Does not register the portfolio routes. |

Three things to know before you expose the API:

- **Loopback only by default.** Without `--allow-remote`, the server refuses to start on any address that is not `localhost` or a loopback IP.
- **No authentication.** Anyone who can reach the address reads everything the API serves.
- **The portfolio is personal data.** The `/v1/portfolio/...` and `/v1/portfolios` routes are on by default. With `--allow-remote`, the server warns that positions, movements and results become accessible; use `--no-portfolio` to serve market data only ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md) (in Portuguese)).

The API has no write routes. Imports, event confirmation and movement recording are done through the [command line](cli.md).

## Conventions

### Requests

- Every route is `GET` and takes its parameters in the query string.
- Dates are `YYYY-MM-DD` (`YYYYMMDD` is also accepted).
- Boolean parameters are true with `1`, `true` or `yes`; any other value is false.
- List parameters accept comma-separated values or the parameter repeated (`types=dividendo,jcp` or `types=dividendo&types=jcp`).
- Instrument filters use the field names of the B3 file: `codneg` (ticker), `tpmerc` (market type, for example `010` = cash market) and `codbdi` (BDI code, B3's code for the kind of instrument/lot, for example `02` = round lot). A ticker can have more than one series; the analytical routes require the filter to identify exactly one.
- Operators such as `>=` need URL encoding. With `curl`, use `-G --data-urlencode`, as in the `/v1/screen` examples.

### Responses

- The body is JSON (`Content-Type: application/json; charset=utf-8`).
- Dates come out as `"YYYY-MM-DD"` text; a date that is not set comes out as `null`.
- Money values (prices, volumes, costs) come out as **decimal text** with two places, for example `"36.50"`, so that no client loses precision. Derived statistics (returns, volatility, ratios) come out as numbers, as fractions: `0.0812` is 8.12%.
- Almost every response carries `revision` (the base's change counter) and `notes`: the caveats that go with the data and must reach whoever reads it. Portfolio responses also carry `warnings`.

### Headers

| Header | When | Content |
|---|---|---|
| `X-Didi-Version` | On every data route (success or error). | Version of the `didi` that is serving. |
| `X-Didi-Revision` | On successful responses from the data routes. | Base revision the response was computed on. |

The index route `GET /v1` does not send these headers; the version comes in the body.

### CSV

The series routes accept `format=csv` and respond with `text/csv; charset=utf-8`. The `locale` parameter picks the dialect: `en` (default; comma as separator, decimal point) or `br` (semicolon, decimal comma, CRLF — for Excel and Google Sheets in Portuguese).

Routes with CSV: `/v1/history`, `/v1/adjusted`, `/v1/events`, `/v1/latest`, `/v1/signals`, `/v1/screen`, `/v1/portfolio/positions`, `/v1/portfolio/statement`, `/v1/portfolio/income`, `/v1/portfolio/sales`, `/v1/portfolio/classes` and `/v1/portfolio/performance` with `rolling=true`. On the others, `format=csv` returns `400 bad_request`. The CSV contains only the rows of the series; summary, notes and cursors stay in the JSON.

```sh
curl 'http://127.0.0.1:8777/v1/history?codneg=PETR4&codbdi=02&from=2025-06-01&format=csv&locale=br'
```

### Pagination

| Routes | Input parameter | Response field |
|---|---|---|
| `/v1/instruments`, `/v1/history`, `/v1/adjusted`, `/v1/screen` | `cursor` | `next_cursor` |
| `/v1/events` | `after_id` | `next_after_id` |
| `/v1/imports` | `before_id` | `next_before_id` |

As long as the continuation field comes in the response, there are more pages: repeat the request with the same parameters plus the value you received. A `cursor` is opaque and tied to the base revision: if the base changes between two pages, the response is `409 revision_changed` and the query must start over.

### Errors

An error comes with the matching HTTP status and this body:

```json
{"error": "analytics: ticker matches more than one instrument; pass codbdi", "code": "ambiguous_instrument"}
```

`error` is the message for people; `code` is stable and lets the program decide what to do.

| Status | `code` | When |
|---|---|---|
| 400 | `bad_request` | Invalid parameter or missing required one (malformed date, invalid screening criterion, `format=csv` on a route without CSV). It is the code of any error without a more specific classification. |
| 400 | `bad_cursor` | The `cursor` is not valid. |
| 400 | `ambiguous_instrument` | The ticker matches more than one series; pass `codbdi`. |
| 404 | `unknown_instrument` | The instrument is not in the base. |
| 404 | `unknown_portfolio` | There is no portfolio with that name. |
| 404 | `no_data` | There is no data to answer with: no observation in the window, portfolio without active movements, fewer than two dates in common with the benchmark, rate or inflation series missing from the base. |
| 409 | `revision_changed` | The base changed since the cursor was issued; start the query over. |
| 422 | `unadjustable` | `strict=true` and the series has stretches that cannot be adjusted. |

A path that does not exist returns `404` and a method other than `GET` returns `405`, both in plain text, without the JSON body above. With `--no-portfolio`, the portfolio routes do not exist and fall into the first case.

## Index and status

### `GET /v1`

Describes the service itself. No parameters.

Returns `service` (`"didi"`), `version`, `read_only` (`true`), `portfolio` (whether the portfolio routes are on), `routes` (a map from route to its short parameter list, in which `*` marks the required ones) and `notes` (the general caveats about prices and indicators, plus the portfolio ones when it is on).

```sh
curl http://127.0.0.1:8777/v1
```

### `GET /v1/status`

Summary of the base. No parameters.

Returns `revision`, `instruments`, `observations`, `first_date`, `last_date`, `today`, `weekdays_behind` (weekdays between the last trading day in the base and today; holidays count), `imports`, `failed_imports`, `last_import_at`, `open_conflicts` and `note`. With the portfolio on, it also carries `portfolio`, with counts and dates only (`portfolios`, `movements`, `cancelled`, `first_date`, `last_date`, `note`), never amounts.

```sh
curl http://127.0.0.1:8777/v1/status
```

Illustrative response:

```json
{
  "revision": 42,
  "instruments": 5200,
  "observations": 3100000,
  "first_date": "2020-01-02",
  "last_date": "2025-06-30",
  "today": "2025-07-01",
  "weekdays_behind": 1,
  "imports": 18,
  "failed_imports": 0,
  "last_import_at": "2025-07-01T09:12:44Z",
  "open_conflicts": 0,
  "note": "...",
  "portfolio": {"portfolios": 1, "movements": 24, "cancelled": 0, "first_date": "2023-02-10", "last_date": "2025-06-12", "note": "..."}
}
```

### `GET /v1/coverage`

What the base contains: quotes, events and reference series.

| Parameter | Required | Meaning |
|---|---|---|
| `codneg` | no | Ticker; when given, the response details each of its series. |
| `tpmerc` | no | Market type. |
| `codbdi` | no | BDI code. |
| `granularity` | no | `year` (default) or `month`. |

Returns `revision`, `instruments`, `observations`, `first_date`, `last_date`, `buckets` (a list of `period` and `count`), `per_instrument` (only with `codneg`), `note`; `events`, with the coverage of the events base (`events` by source, type and status; `documents` by status; `first_com_date`, `last_com_date`, `open_proposals`, `orphan_events`, `unsettled_refiled_acts`, `reviewed_pairs`, `known_gaps`); and `reference_series` (a list of `series`, `first`, `last`, `points`).

Query this route before concluding that a piece of data does not exist. Read `known_gaps`: distributions of real-estate funds (FIIs), BDRs and ETFs, for example, are in the base only if they were imported manually.

```sh
curl 'http://127.0.0.1:8777/v1/coverage?codneg=PETR4&granularity=month'
```

### `GET /v1/imports`

Import history, from the most recent to the oldest.

| Parameter | Required | Meaning |
|---|---|---|
| `status` | no | `completed`, `failed` or `noop`. |
| `limit` | no | Rows per page (default 50, cap 500). |
| `before_id` | no | Only imports with an id lower than this one. |

Returns `revision`, `imports` and `next_before_id`. Each import carries `id`, `file_name`, `sha256`, `status`, `revision`, `generated_on`, `started_at`, `finished_at`, the counts `records_total`, `accepted`, `duplicated`, `conflicted`, `out_of_scope`, `rejected`, `open_conflicts`, and `note`.

```sh
curl 'http://127.0.0.1:8777/v1/imports?status=completed&limit=10'
```

## Instruments and series

### `GET /v1/instruments`

Searches instruments by ticker (prefix), short name (substring) or exact ISIN (the international code of the instrument).

| Parameter | Required | Meaning |
|---|---|---|
| `text` | no | Text to search for. |
| `tpmerc` | no | Market type. |
| `codbdi` | no | BDI code. |
| `limit` | no | Rows per page (default 50, cap 500). |
| `cursor` | no | Continuation of a previous page. |
| `group_by` | no | Aggregates instead of listing: `codbdi`, `especi` or `codbdi,especi`. |

Returns `revision`, `total_matching` (before pagination), `instruments`, `next_cursor` and, with `group_by`, `groups`. Each instrument carries `id`, `codneg`, `tpmerc`, `codbdi`, `nomres` (short name), `especi` (the instrument's specification), `codisi` (ISIN), `first_date`, `last_date` and `observations`.

```sh
curl 'http://127.0.0.1:8777/v1/instruments?text=PETR&codbdi=02'
```

### `GET /v1/history`

Raw daily series: nominal prices, as quoted on the day, with no adjustment for distributions (proventos), splits or inflation.

| Parameter | Required | Meaning |
|---|---|---|
| `codneg` | **yes** | Ticker. |
| `tpmerc` | no | Market type. |
| `codbdi` | no | BDI code. |
| `from` | no | First date, inclusive. |
| `to` | no | Last date, inclusive. |
| `limit` | no | Rows per page (default 500, cap 5000). |
| `cursor` | no | Continuation of a previous page. |

Returns `revision`, `instruments` (what the filter found; an empty list means an unknown ticker), `from`, `to`, `items`, `next_cursor` and `notes`. Each item carries `instrument_id`, `trade_date`, `codneg`, `tpmerc`, `codbdi`, `nomres` (short name), `especi` (instrument specification), `codisi` (ISIN), `dismes` (distribution number), `currency`, `fatcot` (quotation factor: `1000` means the price is per lot of one thousand), `open`, `high`, `low`, `average`, `close`, `bid`, `ask`, `trades`, `quantity` (units traded), `volume` (financial volume) and the provenance (`import_id`, `line`).

A date without an item means "no observation in the base", not zero.

```sh
curl 'http://127.0.0.1:8777/v1/history?codneg=PETR4&codbdi=02&from=2025-06-01&to=2025-06-30'
```

Illustrative response (one item):

```json
{
  "revision": 42,
  "instruments": [{"id": 310, "codneg": "PETR4", "tpmerc": "010", "codbdi": "02", "nomres": "PETROBRAS", "especi": "PN  N2", "codisi": "BRPETRACNPR6", "first_date": "2020-01-02", "last_date": "2025-06-30", "observations": 1362}],
  "from": "2025-06-01",
  "to": "2025-06-30",
  "items": [
    {"instrument_id": 310, "codneg": "PETR4", "tpmerc": "010", "codbdi": "02", "trade_date": "2025-06-02", "nomres": "PETROBRAS", "especi": "PN  N2", "currency": "R$", "fatcot": 1, "codisi": "BRPETRACNPR6", "dismes": "100", "open": "31.20", "high": "31.75", "low": "31.02", "average": "31.40", "close": "31.58", "bid": "31.57", "ask": "31.58", "trades": 41250, "quantity": 28400000, "volume": "891760000.00", "import_id": 17, "line": 912}
  ],
  "notes": ["..."]
}
```

### `GET /v1/adjusted`

Daily series adjusted for corporate events.

| Parameter | Required | Meaning |
|---|---|---|
| `codneg` | **yes** | Ticker. |
| `tpmerc` | no | Market type. |
| `codbdi` | no | BDI code. |
| `from` | no | First date, inclusive. |
| `to` | no | Last date, inclusive. |
| `mode` | no | `all` (default; share events and cash distributions) or `stock` (only events that change the number of shares). |
| `strict` | no | Boolean. With `true`, any stretch that cannot be adjusted becomes a `422 unadjustable` error. |
| `limit` | no | Rows per page (default 500, cap 5000). |
| `cursor` | no | Continuation of a previous page. |

Returns `revision`, `method`, `mode`, `instruments`, `from`, `to`, `items`, `next_cursor`, `events_used` (the events applied), `unadjustable` (stretches without adjustment, with `from`, `to`, `event_id` and `reason`) and `notes`. Each item has every field of `/v1/history` plus `factor` (the cumulative multiplier), `adj_open`, `adj_high`, `adj_low`, `adj_average`, `adj_close`, `adj_bid`, `adj_ask` (decimal text with six places), `adj_quantity` and `adjustable`. On items with `adjustable: false`, the `adj_*` fields do not appear.

```sh
curl 'http://127.0.0.1:8777/v1/adjusted?codneg=PETR4&codbdi=02&from=2024-01-01&mode=all'
```

### `GET /v1/latest`

Latest observation of each ticker.

| Parameter | Required | Meaning |
|---|---|---|
| `codnegs` | **yes** | Comma-separated tickers. |
| `tpmerc` | no | Market type. |
| `codbdi` | no | BDI code. |

Returns `revision`, `quotes` (each with `instrument` and `latest`, an observation in the `/v1/history` format), `not_found` (tickers with no instrument in the base) and `notes`. "Latest" is the latest one imported: check `latest.trade_date`.

```sh
curl 'http://127.0.0.1:8777/v1/latest?codnegs=PETR4,VALE3&codbdi=02'
```

### `GET /v1/events`

Corporate events of an instrument: cash distributions, splits, reverse splits, bonus issues.

| Parameter | Required | Meaning |
|---|---|---|
| `codneg` or `isin` | **yes** (one of the two) | Ticker or ISIN. |
| `from` | no | Data-com (the last day on which a buyer still gets the right) greater than or equal to this one. |
| `to` | no | Data-com less than or equal to this one. |
| `types` | no | List: `dividendo` (dividend), `jcp` (interest on equity, JCP), `rendimento` (fund distribution), `provento_dinheiro` (cash distribution), `desdobramento` (split), `grupamento` (reverse split), `bonificacao` (bonus issue). |
| `statuses` | no | List: `proposto` (proposed), `confirmado` (confirmed), `rejeitado` (rejected), `cancelado` (canceled). Default: `confirmado` and `proposto`. |
| `limit` | no | Maximum number of rows (default 200, cap 5000). |
| `after_id` | no | Only events with an id greater than this one. |

Returns `revision`, `isins` (the ISINs the filter matched), `events`, `next_after_id` and `notes`. Each event carries `id`, `isin`, `type`, `status`, `source`, `approval_date`, `com_date`, `ex_date`, `ex_date_derived` (ex date inferred from the base's trading calendar), `payment_date`, `value` (gross amount per unit, as decimal text), `currency`, `factor_num` and `factor_den` (share events: new quantity = old × num ÷ den), `document_id` and `reason`.

For FIIs, BDRs and ETFs, an empty list means "not imported", not "paid nothing". See [Corporate events](events.md).

```sh
curl 'http://127.0.0.1:8777/v1/events?codneg=PETR4&from=2024-01-01&types=dividendo,jcp'
```

## Analytics

These routes return derived statistics and dated facts. None of them recommends buying, selling or holding assets ([ADR-0001](../design/adr/0001-recomendacoes.md) (in Portuguese)).

### `GET /v1/indicators`

Return, CAGR (compound annual growth rate), volatility, drawdown (the fall from peak to trough) and moving averages.

| Parameter | Required | Meaning |
|---|---|---|
| `codneg` | **yes** | Ticker. |
| `tpmerc` | no | Market type. |
| `codbdi` | no | BDI code; needed when the ticker has more than one series. |
| `from` | no | First date, inclusive. |
| `to` | no | Last date, inclusive. |
| `source` | no | `adjusted` (default) or `raw`. |
| `mode` | no | Adjustment mode when the source is `adjusted`: `all` (default) or `stock`. |
| `rolling` | no | Boolean; includes the daily rows. |
| `windows` | no | Moving-average windows, in trading days, comma-separated (default `21,50,200`). |
| `vol_window` | no | Rolling-volatility window, in trading days (default 21). |

Returns `revision`, `source`, `mode`, `instrument`, `requested` and `covered` (the window requested and the stretch actually used), `clipped` and `clip_reason` (an earlier stretch of the window could not be adjusted and was left out), `events_used`, `unadjustable`, `summary`, `rolling`, `params` and `notes`.

`summary` carries `from`, `to`, `observations`, `first_close`, `last_close`, `total_return`, `cagr`, `volatility` (annualized), `max_drawdown` (a negative fraction) with `max_drawdown_peak` and `max_drawdown_trough`, `high`/`high_date`, `low`/`low_date`, `best_day`/`best_day_date` and `worst_day`/`worst_day_date`. Each `rolling` row carries `date`, `close`, `return`, `log_return`, `averages`, `volatility`, `drawdown` and `cumulative_return`.

```sh
curl 'http://127.0.0.1:8777/v1/indicators?codneg=PETR4&codbdi=02&from=2024-01-01&windows=21,200'
```

### `GET /v1/signals`

Factual, dated conditions of an instrument.

| Parameter | Required | Meaning |
|---|---|---|
| `codneg` | **yes** | Ticker. |
| `tpmerc` | no | Market type. |
| `codbdi` | no | BDI code; needed when the ticker has more than one series. |
| `today` | no | Date that anchors the "days since" signals (default: today). |

Returns `revision`, `instrument`, `as_of` (the last observation), `today`, `signals`, `unavailable` (signals that could not be computed, with `name` and `reason`) and `notes`. Each signal carries `name`, `value`, `unit` (`ratio`, `ratio_annualized`, `brl`, `days`, `count`, `boolean`), `as_of`, `window`, `source` (`adjusted`, `raw`, `events`, `calendar`) and `detail`.

```sh
curl 'http://127.0.0.1:8777/v1/signals?codneg=VALE3&codbdi=02'
```

### `GET /v1/screen`

Lists the instruments whose signals meet the caller's criteria. There are no ready-made lists and no built-in criteria ([PRD-F12](../design/PRD-F12-TRIAGEM.md) (in Portuguese); rule 2-A of ADR-0001).

| Parameter | Required | Meaning |
|---|---|---|
| `where` | no | Criterion `SIGNAL OP NUMBER`. Repeatable; the criteria are joined by AND. |
| `order` | no | `SIGNAL:asc` or `SIGNAL:desc`. Without it, alphabetical order by ticker. |
| `codbdi` | no | BDI code of the universe (default `02`, round lot; any when `tickers` is given). |
| `tpmerc` | no | Market type of the universe (default `010`, cash market). |
| `tickers` | no | Restricts the universe to these tickers, comma-separated. |
| `max_stale_days` | no | Drops instruments whose last observation is more than N weekdays away from the last trading day in the base (default 5). |
| `limit` | no | Rows per page (default 25, maximum 100). |
| `cursor` | no | Continuation of a previous page. |
| `today` | no | Date that anchors the "days since" signals (default: today). |

**`where` syntax.** A signal, an operator and a number: `trailing_yield_12m>=0.06`. The operators are `>=`, `<=`, `>`, `<` and `=`; spaces around the operator are optional. The number is always a literal value: there are no formulas and no comparison between two signals. Ratios are fractions (`0.06` is 6%). For more than one criterion, repeat the parameter (`where=A&where=B`) or separate them with commas inside a single `where`.

**`order` syntax.** A single signal and an explicit direction, separated by a colon: `return_252d:desc`. Ordering by more than one signal is refused.

**Signals accepted** in `where` and `order`: `last_close`, `days_since_last_observation`, `median_volume_21d`, `distance_from_52w_high`, `distance_from_52w_low`, `at_52w_high`, `at_52w_low`, `return_21d`, `return_63d`, `return_126d`, `return_252d`, `return_ytd`, `distance_from_sma_21`, `distance_from_sma_50`, `distance_from_sma_200`, `realized_volatility_21d`, `realized_volatility_63d`, `drawdown_from_peak`, `trailing_distributions_12m`, `distributions_count_12m`, `trailing_yield_12m`.

Returns `revision`, `today`, `summary` (a sentence stating what was examined, how many instruments meet the criteria and how many could not be evaluated), `universe` (`tpmerc`, `codbdi`, `tickers`, `max_stale_days`, `reference_date`, `size`, `excluded_stale`, `unknown_tickers`), `criteria`, `ordered_by` (`null` = alphabetical), `columns` (the signals present in the rows), `matched` (total before pagination), `not_evaluated` (`reason`, `count`, `example`), `rows`, `next_cursor` and `notes`. Each row carries `codneg`, `codbdi`, `isin`, `name`, `especi`, `as_of` and `signals`, a map from signal name to `value`, `unit` and `window`.

The instruments in `not_evaluated` neither meet nor fail the criteria: they lack some signal that is needed. When you pass the result on, pass the `summary` on too.

In the example, the thresholds only illustrate criteria chosen by whoever is querying:

```sh
curl -G 'http://127.0.0.1:8777/v1/screen' \
  --data-urlencode 'where=median_volume_21d>=1000000' \
  --data-urlencode 'where=trailing_yield_12m>=0.06' \
  --data-urlencode 'order=trailing_yield_12m:desc' \
  --data-urlencode 'limit=20'
```

Illustrative response (one row):

```json
{
  "revision": 42,
  "today": "2025-07-01",
  "summary": "...",
  "universe": {"tpmerc": "010", "codbdi": "02", "max_stale_days": 5, "reference_date": "2025-06-30", "size": 480, "excluded_stale": 35, "unknown_tickers": []},
  "criteria": [
    {"signal": "median_volume_21d", "op": ">=", "value": 1000000},
    {"signal": "trailing_yield_12m", "op": ">=", "value": 0.06}
  ],
  "ordered_by": {"signal": "trailing_yield_12m", "direction": "desc"},
  "columns": ["median_volume_21d", "trailing_yield_12m"],
  "matched": 31,
  "not_evaluated": [{"reason": "...", "count": 12, "example": "..."}],
  "rows": [
    {"codneg": "XXXX3", "codbdi": "02", "isin": "BRXXXXACNOR0", "name": "EXEMPLO", "especi": "ON", "as_of": "2025-06-30",
     "signals": {"median_volume_21d": {"value": 15300000, "unit": "brl", "window": "21 observations"}, "trailing_yield_12m": {"value": 0.0712, "unit": "ratio", "window": "com dates in (2024-06-30, 2025-06-30]"}}}
  ],
  "next_cursor": "...",
  "notes": ["..."]
}
```

### `GET /v1/compare`

Asset against benchmark, on the dates they have in common.

| Parameter | Required | Meaning |
|---|---|---|
| `codneg` | **yes** | Ticker of the asset. |
| `tpmerc` | no | Market type of the asset. |
| `codbdi` | no | BDI code of the asset. |
| `benchmark` | no | `CDI` (the Brazilian interbank deposit rate), `SELIC` or a ticker in the base; ETFs serve as proxies for indices (`BOVA11` ≈ Ibovespa). |
| `from` | no | First date, inclusive. |
| `to` | no | Last date, inclusive. |
| `source` | no | Asset side: `adjusted` (default) or `raw`. |

Returns `revision`, `from`, `to`, `observations` (dates in common), `asset` and `benchmark` (each with `name`, `kind` — `instrument` or `rate_index` —, `source`, `describes`, `events_used` and a `summary` like the one in `/v1/indicators`), `excess_return` (asset − benchmark), `relative_return` ((1 + asset) ÷ (1 + benchmark) − 1), `excess_cagr`, `beta`, `correlation` and `notes`.

`CDI` and `SELIC` require the Banco Central series in the base (`didi rates update`).

```sh
curl 'http://127.0.0.1:8777/v1/compare?codneg=ITUB4&codbdi=02&benchmark=CDI&from=2023-01-01'
```

### `GET /v1/rates`

Coverage of the Banco Central reference series (CDI, SELIC, IPCA, the official consumer price index). No parameters.

Returns `revision` and `reference_series`, a list of `series`, `first`, `last` and `points`.

```sh
curl http://127.0.0.1:8777/v1/rates
```

### `GET /v1/real`

Nominal return against return deflated by the IPCA, in whole months.

| Parameter | Required | Meaning |
|---|---|---|
| `codneg` | **yes** | Ticker. |
| `tpmerc` | no | Market type. |
| `codbdi` | no | BDI code. |
| `from` | no | First date, inclusive. |
| `to` | no | Last date, inclusive. |
| `source` | no | Nominal side: `adjusted` (default) or `raw`. |
| `series` | no | Deflator series (default `IPCA`). |

Returns `revision`, `instrument`, `source`, `from` and `to` (the effective nominal window), `nominal` (`total_return`, `cagr`), `inflation` (`series`, `from_month`, `to_month`, `months`, `accumulated`, `last_published`), `real_total_return` ((1 + nominal) ÷ (1 + inflation) − 1), `real_cagr`, `clipped`, `clip_reason` and `notes`.

```sh
curl 'http://127.0.0.1:8777/v1/real?codneg=PETR4&codbdi=02&from=2021-01-01&to=2024-12-31'
```

## Portfolio

These routes exist only when the server starts without `--no-portfolio`. They serve the records you made yourself (movements typed in or imported) and what is derived from them with the confirmed events of the base. They are not broker data and not a tax computation. Estimates and assumptions come declared (`estimated`, `implicit`, `fees_informed`, `stale_days`, `warnings`) and must go along with the data. The model is in [Portfolio](portfolio.md).

In all of them, `portfolio` is the name of the portfolio; without it, `principal` (the main portfolio) is used. A name that does not exist returns `404 unknown_portfolio`.

### `GET /v1/portfolios`

Lists the portfolios. No parameters.

Returns `revision` and `portfolios`, each with `id`, `name`, `description`, `currency`, `created_at`, `movements` (active ones), `first_date` and `last_date`.

```sh
curl http://127.0.0.1:8777/v1/portfolios
```

### `GET /v1/portfolio/positions`

Positions, average cost, market value, cash and flows on a date.

| Parameter | Required | Meaning |
|---|---|---|
| `portfolio` | no | Portfolio name. |
| `at` | no | Reference date (default: last observation in the base). |

Returns `revision`, `portfolio`, `at`, `positions`, `closed` (closed positions), `cash`, the totals `total_cost`, `total_market_value`, `total_value` (market + cash), `total_unrealized`, `total_realized`, `total_income_estimated`, `total_income_recorded`, the flows `deposits`, `withdrawals`, `implicit_deposits`, `transfers_in`, `transfers_out`, the `flows` list, `events_applied`, `warnings` and `notes`.

Each position carries `isin`, `codneg`, `quantity`, `cost`, `average_price` (cost ÷ quantity; it is the portfolio's average cost, not necessarily the tax one), `fees_informed`, `pending_fractions`, `last_close`, `last_close_date`, `stale_days` (weekdays between the last quote and the reference date), `market_value`, `unrealized`, `realized`, `income_estimated`, `income_recorded` and `events_applied`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/positions?at=2024-12-30'
```

### `GET /v1/portfolio/performance`

Performance: TWR (time-weighted return), MWR (money-weighted return, an XIRR-style annual rate), risk and the components of the result.

| Parameter | Required | Meaning |
|---|---|---|
| `portfolio` | no | Portfolio name. |
| `from` | no | First date (default: first movement). |
| `to` | no | Last date (default: last observation in the base). |
| `benchmark` | no | `CDI`, `SELIC` or a ticker in the base; empty = no comparison. |
| `real` | no | Boolean; deflates the TWR by the IPCA (whole months). |
| `rolling` | no | Boolean; includes the daily rows. |
| `cash_mode` | no | `implicit` (default; positions + cash, implicit deposits as flows) or `none` (the assets only). |

Returns `revision`, `portfolio`, `cash_mode`, `requested`, `base_date` (the trading day before `from`, where the index is 1), `from`, `to`, `observations`, `start_value`, `end_value`, `deposits`, `withdrawals`, `implicit_deposits`, `transfers_in`, `transfers_out`, `net_flows`, `result` (`total`, `realized`, `income`, `unrealized`), `twr`, `mwr` (absent when it cannot be solved; `mwr_note` says why), `summary` (CAGR, volatility, drawdown and extremes over the TWR index), `benchmark` (a comparison like the one in `/v1/compare`), `real`, `flows`, `rolling`, `warnings` and `notes`. Each `rolling` row carries `date`, `market_value`, `cash`, `value`, `flow`, `return`, `index` and `drawdown`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/performance?from=2024-01-01&benchmark=CDI&real=true'
```

### `GET /v1/portfolio/income`

Distributions of the portfolio: estimated (confirmed events × position on the data-com) and recorded.

| Parameter | Required | Meaning |
|---|---|---|
| `portfolio` | no | Portfolio name. |
| `from` | no | First credit date. |
| `to` | no | Last credit date (default: last observation in the base). |
| `by` | no | Groups by `month`, `type` or `isin`. |

Returns `revision`, `portfolio`, `from`, `to`, `by`, `items`, `groups`, `total_gross`, `total_withholding`, `total_net`, `total_estimated`, `total_recorded`, `warnings` and `notes`. Each item carries `date` (credit date), `isin`, `codneg`, `type`, `event_id` or `movement_id`, `quantity`, `com_date`, `unit_value`, `gross`, `withholding` (IRRF, the withholding tax; computed only for JCP, the interest on equity), `net`, `estimated`, `superseded` (an estimate replaced by a recorded distribution), `credited_on` (`payment`, `ex` or `recorded`) and `description`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/income?from=2024-01-01&by=month'
```

### `GET /v1/portfolio/statement`

Chronological statement with a running cash balance.

| Parameter | Required | Meaning |
|---|---|---|
| `portfolio` | no | Portfolio name. |
| `from` | no | First date. |
| `to` | no | Last date (default: last observation in the base). |

Returns `revision`, `portfolio`, `from`, `to`, `entries`, `flows`, `cash`, `warnings` and `notes`. Each entry carries `date`, `kind` (`movement`, `event`, `income` or `flow`), `type`, `movement_id` or `event_id`, `isin`, `codneg`, `quantity_delta`, `cash_delta`, `cash_after`, `implicit`, `estimated` and `description`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/statement?from=2024-01-01&to=2024-12-31'
```

### `GET /v1/portfolio/sales`

Sales in a period, by month and asset class, with the realized result. It is input for tax work, not a tax computation.

| Parameter | Required | Meaning |
|---|---|---|
| `portfolio` | no | Portfolio name. |
| `year` | no | Calendar year (an alternative to `from`/`to`). |
| `from` | no | First trade date. |
| `to` | no | Last trade date. Without `year` or `to`, defaults to the latest trade date in the observation database, or today if it has no observations. |

Returns `revision`, `portfolio`, `from`, `to`, `items`, `months` (each month with its totals and the `classes` breakdown), `by_class` (the whole window), `classes` (the class of each ISIN sold), `total_gross`, `total_fees`, `total_net`, `total_cost`, `total_result`, `warnings` and `notes`. Each sale carries `date`, `isin`, `codneg`, `class`, `class_source` (`rule` or `override`), `type` (`venda`, a sale, or `venda_fracao`, a fraction sale), `movement_id`, `quantity`, `fraction_quantity`, `price`, `gross`, `fees`, `net`, `cost` (the average cost written off), `result` and `fees_informed`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/sales?year=2024'
```

### `GET /v1/portfolio/classes`

Asset class of each ISIN that appears in the book.

| Parameter | Required | Meaning |
|---|---|---|
| `portfolio` | no | Portfolio name. |

Returns `revision`, `portfolio`, `classes`, `warnings` and `notes`. Each class carries `isin`, `codneg`, `class` (`acao` (share), `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota` (fund unit), `direito` (right), `recibo` (receipt), `bonus`, `desconhecida` (unknown)), `source` (`rule` or `override`), `rule`, `tokens`, `bdis`, `note`, `warning` and `rule_class` (what the rule would say, when an override is in effect).

```sh
curl http://127.0.0.1:8777/v1/portfolio/classes
```

### `GET /v1/portfolio/movements`

Movements as they were recorded.

| Parameter | Required | Meaning |
|---|---|---|
| `portfolio` | no | Portfolio name. |
| `from` | no | First date. |
| `to` | no | Last date. |
| `all` | no | Boolean; includes the canceled ones. |

Returns `revision`, `portfolio` and `movements`. Each movement carries `id`, `type` (`compra` (buy), `venda` (sale), `subscricao` (subscription), `transferencia_entrada` (transfer in), `transferencia_saida` (transfer out), `venda_fracao` (fraction sale), `provento_recebido` (distribution received), `aporte` (deposit), `retirada` (withdrawal)), `trade_date`, `isin`, `codneg`, `quantity`, `price`, `fees`, `value`, `event_id`, `account`, `note`, `source`, `status` (`ativo`, active, or `cancelado`), `reason` and `created_at`.

```sh
curl 'http://127.0.0.1:8777/v1/portfolio/movements?from=2024-01-01&all=true'
```

## See also

- [Command-line reference](cli.md)
- [MCP server](mcp.md)
- [Go package](go-package.md)
- [Signals and screening](signals-and-screening.md)
- [Portfolio](portfolio.md)
