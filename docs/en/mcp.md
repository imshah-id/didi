# MCP server for assistants

**Language:** [Português](../pt/mcp.md) · English

This page shows how to connect Didi to an AI assistant over the MCP protocol, lists the 17 tools the server exposes with all their parameters, and explains the warnings the server hands to the assistant along with the data. It is for anyone who wants to ask questions in natural language about their own base (the local database) and for anyone integrating Didi with an MCP client.

## What MCP is and why Didi exposes it

MCP (Model Context Protocol) is an open protocol through which an assistant calls "tools" (functions with a name, a description and parameters) offered by an external program. Didi ships with a built-in MCP server: the assistant queries **your local base** of quotes, corporate events, reference rates and portfolio instead of answering from memory. The answer comes with date, coverage and provenance, and whatever is not in the base shows up as absent, not as a made-up number.

The server is **read-only**. Importing files, confirming events and recording portfolio movements remain CLI commands ([Command-line reference](cli.md)).

## How to run it

```sh
didi mcp
```

The server speaks MCP over stdio (standard input and output). You normally do not run it by hand: the MCP client starts the process and talks to it. On startup, the server writes one diagnostic line to standard error with the data directory and the base revision; standard output is reserved for the protocol.

| Flag | Effect |
| --- | --- |
| `--no-portfolio` | Does not register the five portfolio tools (`get_portfolio_*`) and omits the `portfolio` block from `get_coverage`. |

The data directory is the same one the CLI uses: `~/.didi`, the `DIDI_HOME` variable or the global flag `--data DIR`, which goes before the command (`didi --data DIR mcp`).

## How to register it in a client

### Claude Code

```sh
claude mcp add didi -- /path/to/didi mcp
```

To hide the portfolio, add the flag at the end: `claude mcp add didi -- /path/to/didi mcp --no-portfolio`.

### Claude Desktop

In the `claude_desktop_config.json` file:

```json
{
  "mcpServers": {
    "didi": { "command": "/path/to/didi", "args": ["mcp"] }
  }
}
```

### Other clients

Any MCP client that starts a stdio server will do: the command is the path to the `didi` binary and the argument is `mcp`.

After updating the Didi binary, **restart the client**. The server process and the tool list are loaded when the client starts; without a restart, the assistant keeps talking to the old version.

## Tool reference

There are 17 tools, all read-only. In the tables, "Req." says whether the parameter is required. Dates are always `YYYY-MM-DD`.

Three parameters recur in almost all of them:

- `codneg`: the trading code (ticker), such as `PETR4`.
- `tpmerc`: the market type from the B3 file; `010` is the cash market.
- `codbdi`: the BDI code, the classification of the instrument in B3's daily bulletin (`02` round lot, `96` odd lot, `12` real-estate funds, `14` ETFs and other funds). The same ticker can exist under more than one BDI; those are different series.

### Catalog and quotes

#### `search_instruments`

Finds instruments (ticker + market + BDI) observed in the base, with first and last date, number of rows and `total_matching`. With `group_by` it returns counts per group instead of the list, for "how many" or "of which kinds" questions.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `text` | text | no | Ticker prefix, part of the company's short name, or exact ISIN (the instrument's international identifier, `BR...`). Empty lists everything, up to the limit. |
| `tpmerc` | text | no | Market type, for example `010`. |
| `codbdi` | text | no | BDI code. |
| `limit` | integer | no | Instruments per page (default 50, maximum 500). |
| `cursor` | text | no | Opaque cursor taken from the previous page's `next_cursor`. |
| `group_by` | text | no | Aggregates instead of listing: `codbdi`, `especi` or `codbdi,especi`. Returns `groups` with counts and date ranges. |

#### `get_price_history`

Daily series of a ticker, as traded: open, high, low, average, close, best bid and best ask, number of trades, quantity and financial volume. The result is paginated; an empty `instruments` list means an unknown ticker, and empty `items` with `instruments` filled in means no observation in the range.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codneg` | text | yes | Ticker. |
| `tpmerc` | text | no | Market type filter (default: all those in the base). |
| `codbdi` | text | no | BDI filter; use it when the ticker has more than one series. |
| `from` | text | no | First date, inclusive. Empty = from the first observation. |
| `to` | text | no | Last date, inclusive. Empty = up to the last observation. |
| `limit` | integer | no | Rows per page (default 500, maximum 5000). |
| `cursor` | text | no | Cursor from `next_cursor`. Valid for one `revision` of the base; if the base has changed, the tool returns an error and the read starts over. |

#### `get_latest_quotes`

The most recent observation **in the base** for each ticker, always with its date. It is the last imported trading day, not necessarily the exchange's last trading day. Tickers that were not found come back in `not_found`.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codnegs` | list of text | yes | Tickers to look up. |
| `tpmerc` | text | no | Market type filter. |
| `codbdi` | text | no | BDI filter. |

#### `get_coverage`

What the base contains: number of instruments and of observations, first and last date, row count per year or per month. The response also carries the blocks `events` (corporate event coverage), `reference_series` (Banco Central series) and `portfolio` (counts only; absent with `--no-portfolio`).

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codneg` | text | no | Ticker to detail; empty for the whole base. |
| `tpmerc` | text | no | Market type filter. |
| `codbdi` | text | no | BDI filter. |
| `granularity` | text | no | `year` (default) or `month`. |

#### `list_imports`

History of imports of COTAHIST files (B3's historical quotes file), from most recent to oldest: name, SHA-256, generation date, status, base revision after the import and record counts. `open_conflicts` above zero means a file disagreed with data already present and you have not yet decided which to keep.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `status` | text | no | `completed`, `failed` or `noop`; empty for all. |
| `limit` | integer | no | Rows per page (default 50). |
| `before_id` | integer | no | Returns imports with an id lower than this one (use `next_before_id`). |

### Corporate events and adjusted series

The concepts (data-com, JCP, the states `proposto` (proposed) and `confirmado` (confirmed), adjustment modes) are in [Corporate events](events.md).

#### `get_corporate_events`

Events of a ticker or ISIN, from the oldest data-com (the last day on which a buyer still gets the right) to the most recent: type, status, approval, com, ex and payment dates, gross amount per unit or quantity factor, source and provenance. By default it returns `confirmado` and `proposto`.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codneg` | text | no | Ticker; it is resolved to the ISINs observed for it. |
| `isin` | text | no | ISIN, an alternative to `codneg`. |
| `from` | text | no | Com date greater than or equal to this one. |
| `to` | text | no | Com date less than or equal to this one. |
| `types` | list of text | no | Filter: `dividendo` (dividend), `jcp` (interest on equity), `rendimento` (fund distribution), `provento_dinheiro` (cash distribution), `desdobramento` (split), `grupamento` (reverse split), `bonificacao` (bonus issue). |
| `statuses` | list of text | no | Filter: `confirmado`, `proposto`, `cancelado` (canceled), `rejeitado` (rejected) (default: `confirmado` and `proposto`). |
| `limit` | integer | no | Rows per page (default 200). |
| `after_id` | integer | no | Returns events with an id greater than this one (use `next_after_id`). |

#### `get_adjusted_history`

Daily series with prices adjusted backward by the confirmed events: per row, the cumulative `factor`, the adjusted prices and quantity, and the raw fields. The header lists `events_used` and the `unadjustable` stretches (rows with `adjustable=false` and no adjusted price). Paginated like `get_price_history`.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codneg` | text | yes | Ticker. |
| `tpmerc` | text | no | Market type filter. |
| `codbdi` | text | no | BDI filter; use it when the ticker has more than one series. |
| `from` | text | no | First date, inclusive. |
| `to` | text | no | Last date, inclusive. |
| `mode` | text | no | `all` (default: quantity events and cash distributions) or `stock` (quantity events only). |
| `strict` | boolean | no | Fails instead of returning rows that cannot be adjusted. |
| `limit` | integer | no | Rows per page (default 500, maximum 5000). |
| `cursor` | text | no | Cursor from `next_cursor`. |

### Indicators and signals

The calculation conventions are in [Indicators, benchmarks and real return](analytics.md) and in [Signals and screening](signals-and-screening.md).

#### `get_indicators`

Return and risk indicators of a ticker over a window, computed in one call: total return, CAGR, annualized volatility, maximum drawdown with dates, high and low, best and worst day. Optionally, daily rows with moving averages, rolling volatility and drawdown.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codneg` | text | yes | Ticker. |
| `tpmerc` | text | no | Market type filter. |
| `codbdi` | text | no | BDI filter; required when the ticker has more than one series. |
| `from` | text | no | First date, inclusive. |
| `to` | text | no | Last date, inclusive. |
| `source` | text | no | `adjusted` (default) or `raw`. |
| `mode` | text | no | Adjustment mode when `source` is `adjusted`: `all` (default) or `stock`. |
| `rolling` | boolean | no | Includes the daily rows with SMA/EMA, rolling volatility and drawdown (can be large). |
| `windows` | list of integers | no | Moving-average windows, in observations (default 21, 50, 200). |
| `vol_window` | integer | no | Rolling-volatility window, in observations (default 21). |

#### `compare_with_benchmark`

Asset against benchmark on the dates common to both series: total return, CAGR, volatility and maximum drawdown of each leg, excess return, relative return, excess CAGR, beta and correlation.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codneg` | text | yes | Ticker of the asset. |
| `tpmerc` | text | no | Market type filter for the asset. |
| `codbdi` | text | no | BDI filter for the asset; required when the ticker has more than one series. |
| `benchmark` | text | no | `CDI` (the Brazilian interbank deposit rate), `SELIC` or a ticker from the base used as an index proxy: `BOVA11` (default, ≈ Ibovespa), `SMAL11`, `IVVB11`. |
| `from` | text | no | First date, inclusive. |
| `to` | text | no | Last date, inclusive. |
| `source` | text | no | Asset leg: `adjusted` (default) or `raw`. |

#### `get_real_return`

Nominal return and real return (deflated by the IPCA, the official consumer price index) of a ticker over a window, with inflation accumulated over whole months.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codneg` | text | yes | Ticker. |
| `tpmerc` | text | no | Market type filter. |
| `codbdi` | text | no | BDI filter; required when the ticker has more than one series. |
| `from` | text | no | First date, inclusive. |
| `to` | text | no | Last date, inclusive. |
| `source` | text | no | Nominal leg: `adjusted` (default) or `raw`. |

#### `get_signals`

Factual, dated conditions of a ticker, each with value, unit, reference date, window and source. Signals that could not be computed come back in `unavailable`, with the reason.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `codneg` | text | yes | Ticker. |
| `tpmerc` | text | no | Market type filter. |
| `codbdi` | text | no | BDI filter; required when the ticker has more than one series. |
| `today` | text | no | Reference date for "days since" and "upcoming payments" (default: today). |

### Screening

#### `screen_signals`

Returns the instruments whose signals satisfy criteria **given by the caller**, with the values, the universe examined and the instruments that could not be evaluated. It answers "which tickers are in this condition?" without the assistant having to pick tickers from memory. Rules and how to read the result are in [Signals and screening](signals-and-screening.md).

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `criteria` | list of objects | no | Criteria joined by AND. Each object has `signal` (a scalar signal), `op` (`>=`, `<=`, `>`, `<` or `=`) and `value` (a number; ratios are fractions, 5% = 0.05), all three required. An empty list returns the whole universe. |
| `order_by` | text | no | A single signal to sort by; without it, the order is alphabetical by ticker. Requires `direction`. |
| `direction` | text | no | `asc` or `desc`; required with `order_by`. |
| `codbdi` | text | no | BDI of the universe (default `02`, round lot; any BDI when `tickers` is given). |
| `tpmerc` | text | no | Market type of the universe (default `010`, cash market). |
| `tickers` | list of text | no | Restricts the universe to these tickers. |
| `max_stale_days` | integer | no | Drops instruments whose last observation is more than this number of weekdays before the last trading day in the base (default 5). |
| `limit` | integer | no | Rows per page (default 25, maximum 100). |
| `cursor` | text | no | `next_cursor` from the previous page, with the same arguments. |
| `today` | text | no | Reference date for "days since" (default: today). |

### Portfolio

These five tools read the movements you recorded and what Didi derives from them. They are on by default and disappear with `--no-portfolio`. In all of them, an empty `portfolio` means the `principal` (main) portfolio. Concepts are in [Portfolio](portfolio.md).

#### `get_portfolio_positions`

Positions of a portfolio on a date: per ISIN, the current ticker, quantity, total cost, the portfolio's average cost, pending fractions, last close with its date and `stale_days`, market value, unrealized and realized result, estimated and recorded distributions, and events applied; plus cash, totals, external flows and warnings (`warnings`).

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `portfolio` | text | no | Portfolio name. |
| `at` | text | no | Reference date; empty = last observation in the base. |

#### `get_portfolio_performance`

Return of a portfolio over a window: TWR (time-weighted return), MWR (money-weighted return, annual XIRR), CAGR, volatility and drawdown of the TWR index, the result in reais split into realized, distributions and unrealized, initial and final values, and the flows.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `portfolio` | text | no | Portfolio name. |
| `from` | text | no | First date, inclusive; empty = first movement. |
| `to` | text | no | Last date, inclusive; empty = last observation in the base. |
| `benchmark` | text | no | `CDI`, `SELIC` or a ticker from the base used as an index proxy (`BOVA11` ≈ Ibovespa); empty = no comparison. |
| `real` | boolean | no | Also deflates the TWR by the IPCA (whole months). |
| `rolling` | boolean | no | Includes the daily valuation rows (value, flow, return, index, drawdown). |
| `cash_mode` | text | no | `implicit` (default: positions plus cash at 0%, implicit deposits as flows) or `none` (assets only). |

#### `get_portfolio_income`

Cash distributions credited to a portfolio over a window, one item per event or recorded receipt: ticker, type, credit date, quantity on the data-com, gross amount per unit, gross, withholding (withholding tax, IRRF, on JCP), net, and whether it is estimated or recorded.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `portfolio` | text | no | Portfolio name. |
| `from` | text | no | Credit date greater than or equal to this one. |
| `to` | text | no | Credit date less than or equal to this one; empty = last observation in the base. |
| `by` | text | no | Grouping: `month`, `type` or `isin`; empty = just the items. |

#### `get_portfolio_statement`

Chronological ledger of a portfolio over a window: movements as recorded, quantity events applied on the ex date, distribution credits and cash flows, each row with the changes in quantity and in cash and the running cash balance. Use it to explain a position or a number from the other tools.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `portfolio` | text | no | Portfolio name. |
| `from` | text | no | First date, inclusive. |
| `to` | text | no | Last date, inclusive; empty = last observation in the base. |

#### `get_portfolio_sales`

Sales of a portfolio over a window, one item per sale (gross, fees informed, net, average cost written off and realized result), totaled by month and by asset class. It is an **input** to your own tax computation, not a tax computation.

| Parameter | Type | Req. | Meaning |
| --- | --- | --- | --- |
| `portfolio` | text | no | Portfolio name. |
| `year` | integer | no | Calendar year; an alternative to `from`/`to`. |
| `from` | text | no | Trade date greater than or equal to this one. |
| `to` | text | no | Trade date less than or equal to this one; empty = last observation in the base. |

## What the server tells the assistant

The server instructions and the tool descriptions carry warnings that the assistant reads before answering. They exist so that the answer does not say more than the base knows. It is worth knowing them so you can hold the assistant to them.

- **Coverage depends on what you imported.** Before concluding that a piece of data does not exist, the assistant should check `get_coverage` or the `instruments` field of the response.
- **Prices are nominal.** The prices from `get_price_history` and `get_latest_quotes` are the ones from the trading day, with no adjustment for distributions, splits, reverse splits or inflation. A price series is not total return.
- **Currency and quotation factor per row.** Each row carries its own currency (`modref`) and its quotation factor (`fatcot`). A `fatcot` of 1000 means the price refers to a lot of 1000 units; rows with a different `fatcot` or currency are not directly comparable.
- **Absence is not zero.** A date with no row means there is no observation in the base for that instrument; it is not a zero price and nothing is filled in with the previous value.
- **A ticker is not a permanent identity.** The same company may appear under different codes over time, and Didi does not reconcile them.
- **Volume is not quantity.** Volume is the financial volume, in currency; quantity is the number of units traded.
- **"Latest quote" is the latest one imported.** The assistant should compare `trade_date` with today's date before calling a price "current".
- **Proposed events do not enter the adjustment.** Events with status `proposto` were suggested by a price-jump detector and only enter the adjusted series after a person confirms them. Distribution amounts are gross per unit. The adjusted series is a derived view, with no reinvestment and no tax. Automatic coverage of distributions from the CVM (the Brazilian securities regulator) starts in October 2022; before that, only what was entered by hand.
- **Distributions of FIIs, BDRs and ETFs depend on manual import.** There is no automatic source: these distributions exist in the base only if you imported them with `didi events import-csv FILE --reason R`. For these instruments (FIIs are real-estate funds), "no events" means "not imported", not "paid nothing".
- **No recommendations.** Didi does not recommend buying, selling or holding, and nothing it returns is a buy or sell signal. If you ask whether you should buy or sell, the assistant should present the facts and state plainly that any conclusion is its own, not the system's, that it is not investment advice and that it does not replace a licensed professional. The reasons are in [ADR-0001](../design/adr/0001-recomendacoes.md) (in Portuguese).
- **What to always report.** The analysis tools ask the assistant to state the slice actually used: in `get_indicators`, `source`, `covered`, `events_used` and `revision`; in `compare_with_benchmark`, `observations`, the effective `from`/`to` and the proxy warning; in `get_real_return`, the effective `from`/`to`, the months accumulated and the clipping (`clipped`).
- **Portfolio data are your own records and are personal.** They are movements you typed or imported, not broker data; everything else is derived from them and from the confirmed events. Estimates and assumptions must be repeated to you: estimated distributions (`estimated=true`), implicit deposits (`implicit=true`), fees not informed, stale quotes (`stale_days`), bonus issues with no declared value. The average cost is the portfolio's, not necessarily the tax one, and Didi does not compute tax ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md)). The assistant should not repeat these data beyond what you asked for, nor draw advice from them.

### The mandatory block of `screen_signals`

Screening has an obligation of its own, written at the end of the tool description. Every answer that uses a `screen_signals` result, including when the assistant goes further and builds a shortlist, an allocation or a portfolio, must contain:

1. The `summary` of the result, rewritten in your language: how many instruments were examined and how the universe was defined, how many satisfy the criteria, and how many **could not be evaluated** and why. The latter neither pass nor fail.
2. The criteria used, saying whether each number came from you or is an assumption of the assistant's own. The base stores no thresholds, criteria or ready-made lists.
3. That the result is the set that satisfies those criteria, in the order requested, and **not** a selection, a quality ranking or a portfolio. Choosing among the rows, weighing them and drawing conclusions is up to the assistant, not the system.

An answer that shows tickers obtained through screening without item 1 hides what was left out and is incomplete. The description also warns that the base has no sector classification and no fundamentals, and that, before trusting `trailing_yield_12m`, the assistant should look at the `events` block of `get_coverage`: with `unsettled_refiled_acts` above zero, the same distribution may be counted twice.

## Example questions

| Question | Tools that answer it |
| --- | --- |
| "What is in my base? Up to what day do the quotes go?" | `get_coverage` |
| "Which Petrobras tickers exist in the base?" | `search_instruments` |
| "How many real-estate funds does the base have?" | `search_instruments` with `group_by` |
| "What was the close of VALE3 in March 2024?" | `get_price_history` |
| "What is the latest quote of ITUB4 and of BBDC4?" | `get_latest_quotes` |
| "Was my last file imported without conflicts?" | `list_imports` |
| "Which distributions did PETR4 have with a data-com in 2025?" | `get_corporate_events` |
| "Give me the MGLU3 series adjusted for splits and reverse splits." | `get_adjusted_history` with `mode` = `stock` |
| "What were the return and the largest drawdown of WEGE3 since 2023?" | `get_indicators` |
| "How much did PETR4 return since 2023 against the CDI?" | `compare_with_benchmark` with `benchmark` = `CDI` |
| "Did ITSA4 beat inflation over the last three years?" | `get_real_return` |
| "How far is TAEE11 from its 52-week high? How much did it distribute in 12 months?" | `get_signals` |
| "Which round-lot stocks have a median volume above R$ 5 million and are more than 20% below their high?" (your own criteria) | `screen_signals` |
| "What is my position today and how much is in cash?" | `get_portfolio_positions` |
| "How much did my portfolio return in 2025 against the CDI, and in real terms?" | `get_portfolio_performance` with `benchmark` and `real` |
| "How much did I receive in distributions per month this year?" | `get_portfolio_income` with `by` = `month` |
| "Why is my average cost of BBAS3 what it is?" | `get_portfolio_statement` |
| "How much did I sell per month and per asset class in 2025?" | `get_portfolio_sales` |

In screening questions, the numbers are yours. If you do not give a threshold, the assistant has to declare what it used as its own assumption.

## Privacy

The server runs on your machine, reads only the local data directory and talks to the client over stdio; it opens no network port and does not change the base.

The portfolio tools expose **your own records** to the assistant: positions, movements, distributions and results. Whatever a tool returns enters the conversation with the assistant and is handled according to the rules of the product you use. If you do not want the portfolio within the assistant's reach, register the server with `--no-portfolio`: the five `get_portfolio_*` tools cease to exist, the server instructions do not mention them and `get_coverage` does not carry the `portfolio` block. The other tools return only market data, events and reference series.

## See also

- [Signals and screening](signals-and-screening.md)
- [Indicators, benchmarks and real return](analytics.md)
- [Portfolio](portfolio.md)
- [HTTP API](http-api.md)
- [ADR-0001: no recommendations](../design/adr/0001-recomendacoes.md) (in Portuguese)
