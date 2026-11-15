# Concepts and semantics

**Language:** [Português](../pt/concepts.md) · English

This page gathers the ideas you need to keep in mind to read correctly what
Didi returns: what identifies an instrument, what a nominal price and an
adjusted price are, what a date without a row means, what the base revision
is (the base is the local database) and where fact ends and judgment begins.
It applies to the CLI, the MCP server, the HTTP API and the Go package, which
share the same core and the same warnings.

## Identity of an instrument

In Didi, an instrument is the combination of three fields of the COTAHIST
file:

| Field | Name in the base | What it is |
| --- | --- | --- |
| Ticker | `codneg` | The trading code, such as `PETR4`. |
| Market | `tpmerc` | The market type. Didi stores only `010`, the cash market (*mercado à vista*). |
| BDI | `codbdi` | The code from the Boletim Diário de Informações (B3's daily bulletin): B3's code for the kind of instrument and lot. `02` is the round lot (*lote-padrão*). |

The same ticker can appear with more than one BDI over time: each combination
is a separate series. In text output the three appear together, as
`PETR4/010/02`. To see the series of a ticker, use `didi search PETR4`; for
the distribution by BDI, `didi search --group-by codbdi`.

Two practical consequences:

- **Tickers are not permanent identities.** The same company can appear under
  different codes over the years. Didi does not reconcile: each ticker is read
  as it is in the file.
- **The ISIN is the key for events.** The ISIN (International Securities
  Identification Number, such as `BRPETRACNPR6`) is the international code of
  the instrument. Each observation stores the ISIN of that day, and corporate
  events are recorded by ISIN; it is through the ISIN that a distribution
  (*provento*, a cash distribution) reaches the series of a ticker.

Commands that compute over a single series (`indicators`, `signals`,
`compare`, `real`) require `--bdi` when the ticker has more than one.

## Nominal prices

`didi query`, `didi latest` and the equivalent tools and routes return prices
**as they were traded on the day**. They are not adjusted for dividends,
splits (*desdobramentos*), reverse splits (*grupamentos*) or inflation.

A nominal series is not a return series. A 50% drop from one day to the next
may be a 1-for-2 split; a series that looks flat may have paid distributions
the whole time. To compare prices over time, use the adjusted series.

## Adjusted prices

`didi adjusted` (or `didi query --adjusted`) returns, next to the traded
price, the price **adjusted backward** by the confirmed corporate events: the
prices before each ex date are multiplied by a factor, so that the series
becomes continuous.

| Event | Factor applied to the prices before the ex date |
| --- | --- |
| Cash distribution | `(Pcom − D × fatcot) / Pcom`, where `Pcom` is the close of the instrument itself on the data-com (the last day on which a buyer still gets the right) and `D` is the gross value per unit. |
| Split, bonus issue (*bonificação*), reverse split | Old quantity divided by the new one. |

Traded quantities are scaled by the inverse of the factors of stock events;
the financial volume does not change.

There are two modes:

| Mode | What it applies | When to use it |
| --- | --- | --- |
| `all` (default) | Stock events and cash distributions. | To approximate the return of price plus distributions. |
| `stock` | Only the events that change the number of shares. | To remove the steps of splits and reverse splits, keeping the price without the effect of distributions. |

What to remember about the adjusted series:

- **It is derived.** It is recomputed on every query and never stored; the raw
  series never changes. If an event is confirmed, corrected or canceled, the
  adjusted series changes with it. The response states the revision and the
  events used.
- **It uses gross values.** Distributions enter at their gross value, without
  tax and without reinvestment. With the `all` mode, the return approximates
  price plus distributions before taxes; **it is not net total return**.
- **It only holds where there are events.** Automatic coverage of cash
  distributions starts in October 2022; earlier stretches are only adjusted by
  the events you entered or confirmed.
- **It may have unadjustable stretches.** When the price on the data-com is
  missing, the currency differs or the event is incomplete, the rows of the
  stretch come with `adjustable=false` and without adjusted prices (in text
  output, `(n/a)`). With `--strict`, the command fails instead of returning a
  partial series.

Details of the computation are in [Corporate events](events.md).

## Quotation factor and currency per row

Each row carries its own currency (`currency`, the MODREF field of the file)
and its own quotation factor (`fatcot`). The quotation factor says how many
units the price refers to: `1` means price per unit; `1000`, price per lot of
one thousand.

Rows with different `fatcot` or currency **are not directly comparable**.
Before computing a change between two dates, check that both fields are the
same in the two rows.

## A missing row is not zero

A date without a row means that **there is no observation in the base** for
that instrument on that day. It is not a zero price, it is not zero volume and
it is not filled with the previous value.

The absence can have several causes, which the base cannot tell apart on its
own: the instrument did not trade, there was no trading session, the file for
that day was not imported. Use `didi coverage` to see what was loaded; the row
count per period shows what is there, but does not prove that every expected
trading day is present.

The same principle holds everywhere: Didi states what it does not know instead
of assuming. See [Absent, unavailable, not evaluated](#absent-unavailable-not-evaluated).

## Financial volume and quantity

They are two different measures:

- **Quantity** (`quantity`): the number of units traded.
- **Volume** (`volume`): the financial volume, in currency.

`trades` is the number of trades.

## "Latest quote" is the latest imported

`didi latest` returns the latest observation **the base has**, not the latest
trade that happened in the market. If the base is three days behind, the
"latest" quote is three days old. Always check the date that comes with the
value and, when in doubt, the `freshness` line of `didi status`.

## Base revision and cursors

The **revision** is a counter that goes up whenever the base changes: an
import that adds quotes, a resolved conflict, a confirmed or canceled event,
a rates update, a portfolio movement. Every response states the revision at which it was computed (in the HTTP API,
also in the `X-Didi-Revision` header).

It serves two purposes:

- **Knowing whether two results are comparable.** Derived values (adjusted
  series, indicators, portfolio position) computed at different revisions may
  differ without there being an error.
- **Protecting pagination.** Long queries come in pages, and each page carries
  a cursor for the next one. The cursor is tied to the revision at which it
  was issued: if the base changes midway, the continuation is refused and you
  restart the query. Without this, the pages could mix two states of the base.

## Import guarantees

| Guarantee | What it means |
| --- | --- |
| Atomic | An import that fails or is interrupted leaves nothing visible in the base. |
| Idempotent | The same file, recognized by the SHA-256 of its content, is recorded as `noop`. An observation that already exists with identical values, coming from another file, is counted as duplicated. |
| Explicit conflict | An observation that already exists with **different** values is recorded as a conflict, and the existing data is kept until you decide with `didi resolve`. Nothing is overwritten silently. |
| Provenance | Each quote points to the import and the line of the file it came from, and the original file is preserved in `originals/`. |

## Fact, derived statistic and judgment

Didi separates three things.

| Layer | Examples | Nature |
| --- | --- | --- |
| Facts | Imported quotes, confirmed events, reference rates, the movements you recorded. | Stored in the base, with provenance. |
| Derived statistics | Adjusted series, indicators, signals, comparison with a benchmark, real return, portfolio position and performance. | Computed on the fly, never stored; they change when the facts change. |
| Judgment | "Is it worth buying?", "is it expensive?", "how much tax do I owe?" | **Outside Didi.** |

Two design decisions fix this boundary:

- **No recommendations** ([ADR-0001](../design/adr/0001-recomendacoes.md) (in Portuguese)).
  Didi does not recommend buying, selling or holding, and nothing it returns
  is a buy or sell signal. Signals are dated factual statements ("the close is
  this far from the 200-day average"), without evaluative vocabulary.
  Screening (`didi screen`) lists the instruments that satisfy criteria **that
  you chose**: there are no ready-made lists or built-in thresholds, and the
  order of the result is that of a fact, not of merit. The conclusion is
  yours, and it does not replace a licensed professional.
- **No tax assessment** ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md)).
  The portfolio exposes inputs (sales by month and class, realized result,
  average cost), not the amount owed. The average cost is that of the recorded
  portfolio, which only matches the tax one if it contains all the positions
  of the same CPF (the Brazilian individual taxpayer number).

## Corporate events

### Types

| Type | What it is |
| --- | --- |
| `dividendo` | Cash dividend. |
| `jcp` | Interest on equity (JCP, *juros sobre capital próprio*), a cash distribution subject to withholding tax (IRRF). |
| `rendimento` | Fund distribution (*rendimento*), paid out by funds (for example, real-estate funds, FIIs). |
| `provento_dinheiro` | Cash distribution whose type (dividend or JCP) the source did not state unambiguously. |
| `desdobramento` | Split: each share becomes several. |
| `grupamento` | Reverse split: several shares become one. |
| `bonificacao` | Bonus issue: new shares distributed to shareholders. |

### Status

| Status | Meaning | Enters the adjustment? |
| --- | --- | --- |
| `proposto` (proposed) | Suggested by the price-jump detector; awaits your decision. | No |
| `confirmado` (confirmed) | Read from a source document, entered or confirmed by you. | **Yes** |
| `rejeitado` (rejected) | A proposal you discarded. | No |
| `cancelado` (canceled) | Replaced by a refiling (*reapresentação*) from the company or by a manual correction; keeps a pointer to the event that replaced it. | No |

**Only confirmed events adjust series**, enter indicators and signals and
move the portfolio. Source events are never edited: a correction creates a new
event and cancels the previous one. Every manual action requires a reason
(`--reason`) and stays in the audit trail.

### The three dates

| Date | What it marks |
| --- | --- |
| Data-com (`com_date`) | The last day on which whoever holds the instrument is entitled to the event. |
| Ex date (`ex_date`) | The first trading day on which the instrument trades without the right. The price adjustment applies from this date on. |
| Payment (`payment_date`) | When the money is credited. |

When the source does not state the ex date, Didi derives it from the calendar
of the base itself: the first trading day after the data-com. These cases come
marked (`ex_date_derived` in JSON; `ex*` in text output).

### Gross values

Distribution values are **gross, per unit**, at the fixed scale of eleven
decimal places of the CVM form (the CVM is the Brazilian securities
regulator). The price adjustment and the yield of the signals use the gross
value. The portfolio is the only place that deducts withholding tax, and only
in the case of JCP; see [Portfolio](portfolio.md).

### Source coverage

| What | Automatic source |
| --- | --- |
| Cash distributions of companies | CVM, since October 2022. Before that, only what you enter. |
| Splits, reverse splits, bonus issues | No structured one: they come from the price-jump detector plus your confirmation. |
| Distributions of real-estate funds, BDRs and ETFs | None: they exist in the base only if you imported them (`didi events import-csv`). |

For the latter, having no events means "not imported", not "paid nothing".
`didi events coverage` lists the known gaps of your base.

## Absent, unavailable, not evaluated

When Didi has no way to compute something, it says so with a dedicated field
and not with a zero. The main cases:

| Where | What appears | How to read it |
| --- | --- | --- |
| Price series | Empty `instruments` list; in text, `no instrument "X" in the base`. | The ticker is unknown to the base. |
| Price series | `instruments` filled and `items` empty; in text, `instrument known, no observations in range`. | The instrument exists, but there are no observations in the range. |
| `latest` | `not_found`; in text, `X: not in the base`. | Ticker unknown to the base. |
| Adjusted series | `adjustable=false`, `unadjustable` list with the reason. | The stretch could not be adjusted; there is no adjusted price for it. |
| Indicators | `clipped=true` with `clip_reason`; in text, `CLIPPED: ...`. | An earlier stretch of the window could not be adjusted and was left out: the computation covers only the stretch in `covered`. A window that merely starts before the base does not count as clipped; compare `requested` with `covered`. |
| Signals | `unavailable` list, with name and reason. | That signal could not be computed for the instrument. |
| Screening | `not_evaluated`, with count, reason and example. | Instruments for which a signal used in the criterion does not exist. They **neither satisfy nor fail** the criterion. |
| Events of FIIs, BDRs, ETFs | No events. | Not imported. |
| Portfolio | `stale_days`, warnings (`warnings`), `estimated=true`, `implicit=true`. | Stale quote, estimated value or presumed deposit: declared, not hidden. |

The general rule: **absence is never treated as zero**. An instrument without
distributions in the base does not have "zero yield"; it has an unknown yield.
When you present a result to someone else, carry along what was left out.

## Scope

- **Market**: only the cash market (`tpmerc = 010`). Records from other
  markets are counted in the import as `out of scope` and
  are not stored.
- **Instruments**: all the BDI codes of the cash market, which includes
  stocks, units, real-estate funds, ETFs, BDRs and the odd-lot market.
- **Frequency**: daily. There is no intraday data.
- **What does not exist in the base**: sector classification and fundamental
  data (earnings, payout, debt).

## See also

- [Getting started](getting-started.md)
- [Corporate events](events.md)
- [Indicators, benchmarks and real return](analytics.md)
- [Signals and screening](signals-and-screening.md)
- [Data sources](data-sources.md)
