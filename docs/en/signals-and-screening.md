# Signals and screening

**Language:** [Português](../pt/signals-and-screening.md) · English

This page describes Didi's signals (factual, dated statements about an instrument) and screening, which goes through the base (the local database) and returns the instruments that satisfy criteria chosen by you. It is for anyone who uses `didi signals` and `didi screen` on the command line and for anyone who consumes the same answers over MCP, HTTP or the Go package. Neither feature recommends, selects or ranks by merit; the page also explains how that boundary is kept.

## Part 1: signals

### What a signal is

A signal is a factual, dated statement about the price series or about the events of an instrument, for example "the last close is 12% below the 200-observation average". It is not a judgment. Each signal carries:

| Field | Meaning |
| --- | --- |
| `name` | Name of the signal; it describes the condition. |
| `value` | The number. |
| `unit` | Unit: `ratio` (fraction), `ratio_annualized` (annualized fraction), `brl` (reais), `days`, `count` or `boolean` (0 or 1). |
| `as_of` | Date the fact refers to. |
| `window` | Window used in the calculation, when there is one. |
| `source` | Where it came from: `adjusted` (series adjusted for events), `raw` (prices as traded), `events` (confirmed events) or `calendar`. |
| `detail` | Supporting data (dates of the high and the low, average, count, payments), when there is any. |

**Units matter.** Ratios are fractions: a return or a yield of 5% is `0.05` in the JSON, in the CSV and in the screening criteria. The CLI's text output shows ratios as percentages for reading only.

Signals are computed on the spot, never stored, and they change when the base or the events change (the `revision` field).

### How to query

```sh
didi signals PETR4
didi signals PETR4 --bdi 02
didi --json signals PETR4
didi --csv signals PETR4
```

| Flag | Meaning |
| --- | --- |
| `--bdi` | BDI code filter (the classification of the instrument in B3's daily bulletin; `02` is the round lot). Required when the ticker has more than one series. |
| `--market` | Market type filter (`TPMERC`). |

The same answers come out through the other ports:

| Port | How |
| --- | --- |
| MCP | tool `get_signals` (`codneg`, `tpmerc`, `codbdi`, `today`) — see [MCP server](mcp.md) |
| HTTP | `GET /v1/signals` (`codneg` required, `tpmerc`, `codbdi`, `today`) — see [HTTP API](http-api.md) |
| Go | `Client.Signals(ctx, didi.SignalsParams{...})` — see [Go package](go-package.md) |

`today` is the reference date for "days since" and "upcoming payments"; the default is today's date.

Illustrative output of `didi signals` (the values are made up):

```
PETR4/010/02  PETROBRAS · as of 2026-11-13 (today 2026-11-15) · revision 128
SIGNAL                       VALUE         WINDOW                                SOURCE    DETAIL
last_close                   R$ 38.4200                                          raw
days_since_last_observation  0 days                                              calendar  last_observation=2026-11-13
median_volume_21d            R$ 912345678.0000  21 observations                  raw
distance_from_52w_high       -6.10%        252 observations                      raw       high_date=2026-08-04
distance_from_52w_low        +21.35%       252 observations                      raw       low_date=2026-01-12
at_52w_high                  no            252 observations                      raw
at_52w_low                   no            252 observations                      raw
return_21d                   +2.48%        21 observations                       adjusted  from=2026-10-14
...
trailing_yield_12m           +9.87%        com dates in (2025-11-13, 2026-11-13]  events
last_distribution            R$ 0.9432                                           events    com_date=2026-08-21 payment_date=2026-11-20
upcoming_payments            1 count                                             events
facts, not recommendations (ADR-0001)
```

The CSV carries the columns `name`, `value`, `unit`, `as_of`, `window` and `source`.

### List of signals

"Observations" are trading days with data in the base for the instrument, not calendar days. The adjusted series is the one in `all` mode (quantity events and cash distributions); see [Corporate events](events.md).

**Price and liquidity (prices as traded)**

| Signal | Meaning | Unit | Series |
| --- | --- | --- | --- |
| `last_close` | Last close in the base. The `detail` carries `fatcot` (the quotation factor: the price is for a lot of that size) and `per_unit` (close divided by the factor). | `brl` | raw |
| `days_since_last_observation` | Weekdays (Monday to Friday) between the last observation and `today`. | `days` | calendar |
| `median_volume_21d` | Median of the daily financial volume over the last 21 observations: how much money changed hands on a typical day. The median ignores the isolated block trade. | `brl` | raw |
| `distance_from_52w_high` | Last close ÷ highest close of the last 252 observations − 1. Zero or negative. | `ratio` | raw |
| `distance_from_52w_low` | Last close ÷ lowest close of the last 252 observations − 1. Zero or positive. | `ratio` | raw |
| `at_52w_high` | 1 if the high of the window occurred on the last observation; otherwise 0. | `boolean` | raw |
| `at_52w_low` | 1 if the low of the window occurred on the last observation; otherwise 0. | `boolean` | raw |

**Return, averages and risk (adjusted series)**

| Signal | Meaning | Unit | Series |
| --- | --- | --- | --- |
| `return_21d`, `return_63d`, `return_126d`, `return_252d` | Current adjusted close ÷ adjusted close N observations ago − 1. | `ratio` | adjusted |
| `return_ytd` | Year-to-date return: against the last adjusted close of the previous year. | `ratio` | adjusted |
| `distance_from_sma_21`, `distance_from_sma_50`, `distance_from_sma_200` | Adjusted close ÷ simple moving average of N observations − 1. | `ratio` | adjusted |
| `realized_volatility_21d`, `realized_volatility_63d` | Sample standard deviation of the last N daily log returns, annualized by √252. | `ratio_annualized` | adjusted |
| `drawdown_from_peak` | Drop of the current adjusted close relative to the highest adjusted close of the available series. Zero or negative. The `detail` carries the peak, its date and the observations since then. | `ratio` | adjusted |

**Distributions (confirmed events)**

| Signal | Meaning | Unit | Series |
| --- | --- | --- | --- |
| `trailing_distributions_12m` | Sum of the cash distributions (proventos), gross per unit, with a data-com in the 365 days up to the last observation. The data-com is the last day on which whoever holds the instrument is entitled to the distribution. | `brl` | events |
| `distributions_count_12m` | How many distributions went into that sum. | `count` | events |
| `trailing_yield_12m` | `trailing_distributions_12m` ÷ last raw close per unit. Before tax, with no reinvestment. | `ratio` | events and raw |
| `last_distribution` | Gross amount per unit of the distribution with the most recent data-com; `as_of` is that data-com and the `detail` carries the type, ex date and payment date. | `brl` | events |
| `upcoming_payments` | How many confirmed distributions have a payment date after `today`; the `detail` lists each one. | `count` | events |

Only events with status `confirmado` (confirmed) and an amount informed are included. Interest on equity (JCP, juros sobre capital próprio) is included at its gross amount, like dividends.

### The `unavailable` list

A signal that could not be computed does not become zero: it leaves the `signals` list and appears in `unavailable`, with `name` and `reason`. Examples of reasons:

- `return_252d`: earlier observations are missing (the reason says how many exist).
- `distance_from_sma_200`, `realized_volatility_63d`, `median_volume_21d`: the window is not yet complete.
- `return_ytd`: there is no observation from the previous year in the base.
- `trailing_distributions_12m`, `distributions_count_12m`, `trailing_yield_12m`, `last_distribution`: there are no confirmed cash distributions for the ISIN (the instrument's international identifier), or the instrument has no ISIN.

Two entries of `unavailable` are not signals but warnings about the window: `52w_window_complete` (the base has fewer than 252 observations, and the 52-week signals use all that exist) and `adjusted_history_complete` (an older stretch could not be adjusted, and the adjusted-series signals cover only the most recent adjustable stretch).

For real-estate funds (FIIs), BDRs and ETFs there is no automatic source of distributions. Without a manual import (`didi events import-csv`), the distribution signals of these instruments stay in `unavailable`; that means "not imported", not "paid nothing".

### The vocabulary rule

Didi issues no recommendation on any port ([ADR-0001](../design/adr/0001-recomendacoes.md), in Portuguese). For signals, this becomes a naming rule: **the name describes the condition, never the action**. `drawdown_from_peak` and `distance_from_sma_200` say what is; there is no signal called "buy" or "oversold".

The rule is checked by the code. The `CheckName` function of the signals package rejects any name that contains one of these terms, and every signal goes through it before being emitted:

`buy`, `sell`, `hold`, `bullish`, `bearish`, `oversold`, `overbought`, `strong`, `weak`, `score`, `rating`, `strength`, `recommend`, `target`, `top`, `best`, `worst`, `rank`, `pick`, `winner`

The last six were added along with screening, to also bar the vocabulary of ranking by merit. By the same decision, there is no aggregation: no "score" or grade combines signals. Combining is judgment, and judgment stays with you. The reasoning is in [PRD-F8](../design/PRD-F8-SINAIS.md).

## Part 2: screening

### The question it answers

"Which instruments in the base are in this condition?" Screening applies **your** criteria to the signals of each instrument in a declared universe and returns those that satisfy all of them, with the values, plus the count of how many could not be evaluated.

It exists because, without it, anyone who wants to start from the whole base ends up choosing from memory which tickers to query, and the universe becomes an implicit, undeclared judgment.

### The rules that prevent a ranking

Screening follows rule 2-A of [ADR-0001](../design/adr/0001-recomendacoes.md) (Amendment 1, in Portuguese). The limits are enforced by the code and hold on every port:

1. **One signal against one threshold per criterion.** Each criterion compares a signal with a number given by you, using `>=`, `<=`, `>`, `<` or `=`.
2. **AND only.** Multiple criteria are joined by conjunction. There is no OR, no arithmetic expression between signals, no weights and no count of "criteria met".
3. **At most one sorting signal, with an explicit direction.** `--order SIGNAL:asc` or `SIGNAL:desc`. Asking for two signals or omitting the direction is an error.
4. **Alphabetical order by default.** Without `--order`, the rows come out by ticker. The order requested is the order of that fact, not of merit.
5. **No ready-made criteria.** The base stores no thresholds, lists or combinations. The numbers come from you.
6. **Declared universe and counted absence.** The answer says what was examined and how many instruments were left without evaluation, with the reason.

A criterion outside these rules is refused with a message that cites the rule.

### Accepted signals

Screening accepts the **scalar** signals, those whose value is a number that stands on its own:

`last_close`, `days_since_last_observation`, `median_volume_21d`, `distance_from_52w_high`, `distance_from_52w_low`, `at_52w_high`, `at_52w_low`, `return_21d`, `return_63d`, `return_126d`, `return_252d`, `return_ytd`, `distance_from_sma_21`, `distance_from_sma_50`, `distance_from_sma_200`, `realized_volatility_21d`, `realized_volatility_63d`, `drawdown_from_peak`, `trailing_distributions_12m`, `distributions_count_12m`, `trailing_yield_12m`

`last_distribution` and `upcoming_payments` are left out: they are structured signals, whose meaning is in the `detail`, and they cannot be compared with a threshold. For those, use `didi signals`.

When writing a threshold, remember the units: ratios are fractions (`0.05` for 5%; a 20% drop is `-0.2`), `median_volume_21d` and prices are in reais, and `at_52w_high`/`at_52w_low` are 0 or 1.

### Command and flags

```sh
didi screen [--where 'SIGNAL OP NUMBER']... [--order SIGNAL:asc|desc] [--limit N] [--cursor C]
            [--bdi 02] [--tickers A,B,C] [--max-stale-days 5]
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--where` | none | Criterion `'SIGNAL OP NUMBER'`. Can be repeated; the criteria are joined by AND. With none, the whole universe is listed. |
| `--order` | alphabetical by ticker | Sorts by one signal with an explicit direction: `SIGNAL:asc` or `SIGNAL:desc`. |
| `--limit` | 25 | Rows per page (maximum 100). |
| `--cursor` | | Continues from a previous page. |
| `--bdi` | `02` | BDI of the universe; any BDI when `--tickers` is given. |
| `--market` | `010` | Market type of the universe (cash market). |
| `--tickers` | | Restricts the universe to these tickers, separated by commas. |
| `--max-stale-days` | 5 | Drops instruments whose last observation is more than N weekdays before the last trading day in the base. |

The other ports:

| Port | How |
| --- | --- |
| MCP | tool `screen_signals` (`criteria`, `order_by` + `direction`, `codbdi`, `tpmerc`, `tickers`, `max_stale_days`, `limit`, `cursor`, `today`) — see [MCP server](mcp.md) |
| HTTP | `GET /v1/screen` (repeatable `where`, `order=SIGNAL:asc\|desc`, `codbdi`, `tpmerc`, `tickers`, `max_stale_days`, `limit`, `cursor`, `today`) — see [HTTP API](http-api.md) |
| Go | `Client.Screen(ctx, didi.ScreenParams{...})`, with `didi.ParseScreenCriterion` and `didi.ParseScreenOrder` to parse the strings — see [Go package](go-package.md) |

### The universe

By default, screening examines the **cash market, round lot (BDI `02`)**, and only the instruments whose last observation is at most 5 weekdays from the last trading day in the base.

Staleness is measured against the **last trading day in the base** for that market (`reference_date`), not against today's date. A base last updated a month ago still has a universe; what drops out are the instruments that stopped trading before that day.

To change the universe:

- `--bdi 12` examines the real-estate funds; their distributions exist in the base only if you imported them.
- `--tickers A,B,C` restricts it to a list of your own. In that case, the BDI filter no longer applies, unless you pass `--bdi`. Tickers that are not in the base come back in `unknown_tickers`.
- `--max-stale-days N` widens or narrows the staleness tolerance; `0` keeps only those that traded on the last trading day in the base.

### The result

With `--json` (and on the other ports), the answer has these fields:

| Field | Meaning |
| --- | --- |
| `revision`, `today` | Base revision and reference date. |
| `summary` | One sentence, made to be repeated, with the universe, how many satisfy the criteria, and how many were not evaluated and why. |
| `universe` | What was examined: `tpmerc`, `codbdi`, `tickers`, `max_stale_days`, `reference_date`, `size` (instruments examined), `excluded_stale` (matched the filter but had stopped trading) and `unknown_tickers`. |
| `criteria` | The criteria applied, as they were understood. |
| `ordered_by` | The signal and direction of the sort; `null` means alphabetical by ticker. |
| `columns` | The signals present in the rows, in display order. |
| `matched` | How many instruments satisfy the criteria, before pagination. |
| `not_evaluated` | List of `reason`, `count` and `example` (one instrument and its specific reason). |
| `rows` | One item per instrument: `codneg`, `codbdi`, `isin`, `name`, `especi`, `as_of` (that instrument's last observation) and `signals` (per signal: `value`, `unit`, `window`). |
| `next_cursor` | Present when there are more pages. |
| `notes` | The warnings that accompany every answer. |

The columns are the signals you cited in the criteria and in the sort, followed by three fixed context columns: `last_close`, `median_volume_21d` and `distributions_count_12m`. They exist so that an isolated number, such as a yield, is never read on its own.

### "Not evaluated" is neither passed nor failed

An instrument goes into `not_evaluated` when a signal used in a criterion or in the sort does not exist for it: the instrument has fewer than 252 observations and you filtered by `return_252d`, or it has no confirmed distributions in the base and you filtered by `trailing_yield_12m`.

That instrument **neither satisfied nor failed**. Treating it as failed would be reading absence as zero: an instrument with no events in the base does not have a "zero yield", it has an unknown yield. That is why it is counted separately, with the reason, and the `summary` repeats the count. When using the result, always look at that number: if it is large, the list of rows says little about the universe.

The context columns do not take anyone out of the evaluation. An instrument that satisfies your criteria but lacks a context signal appears in the list with an empty cell (`—` in the text, empty in the CSV).

### Pagination

When there are more rows than `--limit`, the output carries `next_cursor` (in the text, a line `more: --cursor ...`). Repeat the command with **the same arguments** plus `--cursor`. The cursor is valid for the same base revision, the same day and the same criteria, sort and universe; if any of that has changed, the command returns an error and the read starts over from the first page.

`matched`, `not_evaluated` and `summary` refer to the whole result, not to the page.

### CSV output

```sh
didi --csv screen --where 'median_volume_21d>=1000000' > triagem.csv
didi --csv --locale br screen --where 'median_volume_21d>=1000000' > triagem.csv
```

The CSV has the columns `codneg`, `codbdi`, `isin`, `name`, `as_of` and one column per signal in `columns`. The values are the raw numbers (fractions, not percentages), and a missing signal is an empty cell. `--locale br` uses semicolons and a decimal comma, for spreadsheets in Portuguese. The CSV carries only the rows of the page: the universe and the not-evaluated instruments are in the text output and in the JSON. Over the HTTP API, use `format=csv`.

### A complete example

Suppose **your** criterion is: round-lot instruments with a median financial volume of at least R$ 1 million per day and a yield over the last 12 months of at least 6%. The numbers are an example of a criterion chosen by the person asking; Didi suggests none.

```sh
didi screen --where 'trailing_yield_12m>=0.06' --where 'median_volume_21d>=1000000'
```

Illustrative output (tickers and values made up):

```
universe: market 010, bdi 02, last observation within 5 weekdays of 2026-11-13 — 412 instruments (87 stale left out) · today 2026-11-15 · revision 128
criteria: trailing_yield_12m>=0.06 AND median_volume_21d>=1000000 · ordered by: ticker (alphabetical) · matched 3
TICKER  BDI  NAME       AS OF       trailing_yield_12m  median_volume_21d  last_close  distributions_count_12m
AAAA3   02   EMPRESA A  2026-11-13  +7.12%              5234567.00         21.40       4
BBBB4   02   EMPRESA B  2026-11-13  +11.80%             18400210.50        9.87        1
CCCC11  02   EMPRESA C  2026-11-12  +6.03%              1250000.00         34.15       12
not evaluated (neither satisfy nor fail the criteria):
  3 — median_volume_21d unavailable (e.g. DDDD3: needs 21 observations, have 9)
  118 — trailing_yield_12m unavailable (e.g. EEEE3: no confirmed cash distributions for ISIN BREEEEACNOR0)
your criteria over dated facts; not a selection and not a recommendation (ADR-0001)
```

How to read it:

- **First line: the universe.** 412 instruments of the cash market, BDI `02`, were examined, with an observation within 5 weekdays of November 13, 2026, the last trading day in the base. Another 87 matched the filter but had stopped trading and were left out.
- **Second line: the criteria as understood**, the order (alphabetical, because there was no `--order`) and how many satisfy them: 3.
- **The rows.** Each one has the date of that instrument's last observation (`AS OF`); `CCCC11` is one trading day behind the others. The context columns help you read the yield: `BBBB4` has the highest percentage, but it comes from a single distribution in 12 months (`distributions_count_12m` = 1), which is different from twelve monthly payments.
- **Not evaluated.** 121 instruments were left without evaluation, 118 of them for having no confirmed distributions in the base. They are not "instruments with a yield below 6%": the base simply does not know. With 121 of 412 out of the count, the correct sentence is "3 of the 291 evaluated satisfy the criteria", not "3 of 412".
- **Last line.** The result is the set that satisfies your criteria. It is neither a selection nor a recommendation.

To see the same rows by yield, ask for the sort with an explicit direction: `--order trailing_yield_12m:desc`. That is the order of that fact, and nothing more.

### The limits the tool itself declares

Every answer carries the warnings below in `notes`, and the MCP tool repeats them to the assistant:

- **No sector classification.** The base has no sector or industry; sector diversification cannot be verified here.
- **No fundamentals.** There is no profit, payout or debt; the sustainability of a distribution cannot be verified here.
- **A past yield is a fact about the past.** `trailing_yield_12m` describes the last 365 days at the last close. It rises when the price falls and with extraordinary distributions, and it says nothing about future payments. Read it together with `distributions_count_12m`.
- **Distribution signals reflect only events confirmed in the base.** For companies, documents from the CVM (the Brazilian securities regulator) since October 2022; for FIIs, BDRs and ETFs, only what you imported with `didi events import-csv`.
- **Each value is a dated fact** (see `as_of` per row), and the order, when requested, is that of that signal.

If the event coverage indicates refiled acts not yet resolved (`unsettled_refiled_acts` in `didi events coverage` and in the `events` block of `get_coverage`), the same distribution may be counted twice; check the events of the instruments you keep before trusting the yield. See [Corporate events](events.md).

The design and the decisions behind screening are in [PRD-F12](../design/PRD-F12-TRIAGEM.md) (in Portuguese).

## See also

- [Indicators, benchmarks and real return](analytics.md)
- [Corporate events](events.md)
- [MCP server for assistants](mcp.md)
- [Concepts](concepts.md)
- [ADR-0001: no recommendations and rule 2-A](../design/adr/0001-recomendacoes.md) (in Portuguese)
