# Troubleshooting and frequent questions

**Language:** [Português](../pt/troubleshooting.md) · English

This page lists real situations from using Didi, each with the symptom, the
cause and what to do. It is for people who already have a base (the local
database) and ran into a message or a result they did not expect. At the end
there are short answers to the most common questions about what Didi does and
does not do.

Didi's messages are in English; here they appear as the program prints them.

## Base and updating

### The base is stale

**Symptom.** `didi status` shows a lag and suggests the update:

```
freshness     last trading day in base is 6 weekday(s) before today (2026-03-10)
hint: didi update --download
```

**Cause.** The daily files since the last imported trading day are missing.
The count is of weekdays and **includes holidays**: the value `1` on a Monday,
after a normal Friday, is expected until the file of the day is published.

**What to do.** Download the missing files into `~/.didi/incoming` and run
`didi update`, or let Didi fetch them:

```sh
didi update --download
```

Remember that `didi latest` and the portfolio valuation use the latest
**imported** quote; while the base is stale, so are the results.

### A business day was left without a file

**Symptom.** The update reports days that are not available:

```
window: 3 weekday(s) after 2026-03-02 · downloaded 2 · not available 1 (COTAHIST_D05032026.ZIP)
```

**Cause.** B3's server had no file for that date: it is a holiday, or the
file has not been published yet. It is not an error.

**What to do.** Nothing, most of the time. On every `didi update --download`,
the weekdays without observations in the roughly ten days before the last
trading day are checked again, which picks up files published late. If the day
had a trading session and the file never shows up, download it manually and
import it with `didi import`.

### The download was refused because of the range

**Symptom.**

```
didi: updater: too many weekdays to download one by one; import a monthly or annual file first, or raise --max-days (47 weekdays since 2026-01-02)
hint: download COTAHIST_A<year>.ZIP or COTAHIST_M<mm><year>.ZIP manually into the incoming dir and run 'didi update' again
```

**Cause.** There are more than 30 business days between the last observation
and today. Didi does not download dozens of daily files one by one when a
monthly or annual file solves it with a single request made by you.

**What to do.** Download the monthly or the annual file, put it in
`~/.didi/incoming` and run `didi update`. If you really prefer the daily
files, raise the limit:

```sh
didi update --download --max-days 60
```

On an empty base the message is a different one (`the base is empty; import an
annual file first or pass --from`): start with `didi import` of an annual
file.

### Import conflicts

**Symptom.** The import ends with conflicts, or `didi status` shows
`conflicts     N open`:

```
ok   COTAHIST_A2025.ZIP (COTAHIST.2025, generated 2026-01-05) #7 in 10.1s
     records 3400000 · accepted 12 · duplicated 1699000 · conflicted 3 · out of scope 1700985 · revision 7
     3 conflict(s) recorded; existing data kept. See: didi conflicts --import 7
```

**Cause.** The file carries, for an observation that already exists (same
instrument, same day), values different from the stored ones. It happens, for
example, when B3 republishes a corrected file. Didi **keeps the existing
data** and records the conflict; nothing is overwritten without your decision.

Repeated observations with identical values are not a conflict: they count as
`duplicated`. That is the normal case of importing a monthly or a daily file
on top of the annual file of the same year.

**What to do.** Look at the differences:

```sh
didi conflicts --import 7
```

Illustrative output:

```
#41 XPTO3/010/02 2025-06-12 — existing import #3 line 1520 vs incoming import #7 line 88412 — OPEN
   existing: preult=1015 voltot=204000000
   incoming: preult=1017 voltot=204340000
```

Only the fields that differ appear, with the names of the COTAHIST columns
(`preult` is the last price, `voltot` the volume) and the integer values as
they are stored: the prices in the file have two implied decimal places.

Then decide, with exactly one of the two options and a reason, which stays in
the audit trail:

```sh
# accept the new values
didi resolve --import 7 --accept-incoming --reason "B3 republished the annual file"

# or keep the stored ones and close the conflict
didi resolve --conflict 41 --keep-existing --reason "value checked against the bulletin of the day"
```

`--import N` resolves all the open conflicts of that import; `--conflict`
takes comma-separated ids. `didi conflicts --all` also shows the ones already
resolved. If the message is `stored observation changed since the conflict
was detected`, the observation changed after the conflict was recorded: list
again with `didi conflicts` and reassess before deciding.

### The ticker does not show up

**Symptom.** `no instrument "XPTO3" in the base`, or `XPTO3: not in the base`
in `didi latest`.

**Cause.** No imported file carries this code in the cash market (*mercado à
vista*). It may be a period that was not imported, or the instrument may have
traded under another code (tickers are not permanent identities).

**What to do.** Search by name or by ISIN with `didi search`, and check the
loaded period with `didi coverage`. The message `instrument known, no
observations in range` is a different case: the instrument exists, but not in
the requested range.

### The ticker has more than one series

**Symptom.**

```
didi: analytics: ticker matches more than one instrument; pass codbdi: ...
```

**Cause.** The same ticker exists in the base with more than one BDI code
(B3's code for the kind of instrument/lot); each combination is a separate
series, and commands that compute over a single series (`indicators`,
`signals`, `compare`, `real`) do not choose for you.

**What to do.** See the series with `didi search XPTO3` (`BDI` column) and
pass the one you want:

```sh
didi indicators XPTO3 --bdi 02
```

In `didi query` and `didi adjusted`, without `--bdi`, the rows of all the
series of the ticker come together; use the filter so you do not mix them. In
MCP and in the HTTP API the parameter is called `codbdi`.

## Corporate events

### There are no events for an FII, BDR or ETF

**Symptom.** `didi events list XPTO11` answers `no events`, the adjusted
series is equal to the nominal one and the distribution signals show up as
unavailable.

**Cause.** Distributions (*proventos*) of real-estate funds (FIIs, *fundos
imobiliários*), BDRs and ETFs **have no automatic source**. They exist in the
base only if you imported them. For these instruments, having no events means
"not imported", not "paid nothing".

**What to do.** Put together a CSV with the distributions and import it:

```sh
didi events import-csv rendimentos.csv --reason "Fundos.NET, manual lookup"
```

The columns are `isin` or `codneg`, `type`, `com_date`, `value` or `factor`
and, optionally, `ex_date`, `payment_date`, `approval_date` and `note`. The
reason is mandatory and must say where the numbers come from. The events go in
as confirmed. Format and examples are in [Corporate events](events.md).

### Events before October 2022 are missing

**Symptom.** The adjusted series of a stock does not show old distributions,
and the indicators of long windows come out lower than expected.

**Cause.** The CVM (the Brazilian securities regulator) has only published
distributions in a structured format since October 2022. Before that there is
no automatic source. Splits (*desdobramentos*), reverse splits (*grupamentos*)
and bonus issues (*bonificações*) have no structured source either, in any
period.

**What to do.** Enter what you need, with the origin in the reason:

```sh
didi events add --isin BRPETRACNPR6 --type dividendo --com 2021-08-16 --value 1.03 --reason "company's notice to shareholders"
```

For stock events, use the price-jump detector and confirm the correct
proposals:

```sh
didi events detect MGLU3
didi events confirm 12 --reason "EGM of 2024-05-24 approved a 10:1 reverse split" --factor 1/10
```

The values and identifiers above are examples. `didi events coverage` lists
the known gaps of your base.

### Documents were left pending

**Symptom.** `didi events update` ends with `pending` greater than zero and
suggests `see: didi events pending`; `didi events coverage` carries a `gap:`
line saying how many CVM documents could not be read.

**Cause.** There are two cases, which `didi events pending` separates in the
`STATUS` column:

| Status | Meaning |
| --- | --- |
| `pending` | The document was obtained, but the reader could not extract the distributions (unexpected format). The `NOTE` column says why. |
| `unavailable` | The CVM server did not deliver the PDF. |

The distributions declared only in these documents **are not in the base**,
which understates the distributions and the adjusted returns around those
dates.

**What to do.**

- After updating Didi to a version with the reader fixed, reprocess the
  pending ones:

  ```sh
  didi events update --retry-pending
  ```

- If a specific distribution is missed, enter it manually with
  `didi events add`, citing the document in the reason.

`didi events docs --status pending` lists the same documents with a filter by
status.

### Distributions may be counted twice

**Symptom.** `didi events coverage` shows `unsettled refiled acts` greater
than zero (in JSON, `unsettled_refiled_acts`), or a ticker displays two very
similar distributions with the same data-com (the last day on which a buyer
still gets the right).

**Cause.** Companies refile the distributions form (*formulário de
proventos*). When the refiling (*reapresentação*) is of the same act, it
replaces the rows of the previous version, which become canceled. In some
cases the rule cannot decide whether two rows are the same distribution
refiled or two actual distributions. While there are open cases, the same
distribution may be counted twice.

**What to do.** First see what the deduplication would do, without changing
anything:

```sh
didi events dedup --dry-run
```

The output carries the counts and, for each pair left for review, a `review`
line with the two ids, the values and the reason. Run it without `--dry-run`
to apply the rules. For each remaining pair, consult the documents and decide:

```sh
# the two rows are the same distribution: cancel the one that does not hold
didi events cancel 1234 --reason "refiling: the final value is that of event 1240"

# both distributions exist: record that they are distinct
didi events distinct 1234 1240 --reason "dividend and JCP approved at the same annual general meeting, different values"
```

A pair marked as distinct stops appearing in the review and the two events
remain confirmed; `--withdraw` undoes the mark. The ids above are examples.

### The adjusted series has unadjustable stretches

**Symptom.** `didi adjusted` shows rows with `(n/a)` and a footer such as:

```
250 rows · mode all · revision 12 · 4 event(s) applied · 1 unadjustable stretch(es)
  unadjustable 2023-01-02 → 2023-04-19: no observation of this instrument on com date 2023-04-19 (event #310)
```

In `didi indicators`, the `covered` line carries `CLIPPED: N earlier
observation(s) could not be adjusted (see unadjustable); indicators start at
...`. With `--strict`, `didi adjusted` fails instead of returning the partial
series.

**Cause.** An event could not be turned into a factor, and everything that
comes before it is left unadjusted. The possible reasons:

| Reason in the message | What it means |
| --- | --- |
| `no observation of this instrument on com date ...` | The quote of the instrument on the data-com, which is the basis of the factor, is missing. |
| `observation currency ... differs from event currency ...` | The currency of the quote and that of the event are different. |
| `cash event without value` | A distribution without a value per unit. |
| `stock event without factor` | A split, reverse split or bonus issue without a factor. |
| `distributions are not smaller than the com-date close` | The distributions add up to the data-com close or more; the factor would make no sense. |

**What to do.**

- Read the result as it is: the indicators cover **only** the stretch in
  `covered`, the most recent one that could be adjusted, and not the requested
  window.
- If the data-com quote is missing, import the file for that period.
- If the event is incomplete or wrong, correct it with `didi events replace ID
  ...` (same flags as `didi events add`), which cancels the event and records
  the corrected one in its place.
- If the problem comes from a distribution and you only need to remove the
  steps of splits, use `--mode stock`. To compute over the nominal series,
  `didi indicators --source raw`.

## Assistants and pagination

### The MCP server does not show the new tools after an update

**Symptom.** You updated Didi, but the assistant keeps listing the old tools,
or cannot find a tool described in the documentation.

**Cause.** The client starts the `didi mcp` process and reads the list of
tools when it connects. A process that is already open is still the old
binary.

**What to do.**

1. Restart the client (or its connection to the MCP server).
2. Check that the configuration points to the binary you updated: `go
   install` and `go build` write to different places. `didi version` at the
   configured path settles it.
3. If only the portfolio tools (`get_portfolio_*`) are missing, see whether
   the server was configured with `--no-portfolio`, which hides them on
   purpose.

### Cursor error after the base changed

**Symptom.**

```
didi: query: base revision changed since this cursor was issued; restart the query
```

In the HTTP API, the response is `409` with the code `revision_changed`.

**Cause.** Each pagination cursor is tied to the base revision at which it
was issued. Between one page and the next, the base changed (an import, a
confirmed event, a movement), and continuing would mix two states.

**What to do.** Restart the query from the beginning, without the cursor. In
the CLI, `--all` walks through all the pages at once and reduces the chance of
the base changing midway. Avoid running updates while a long, paginated read
is in progress. A malformed or truncated cursor produces a different error
(`invalid cursor`): copy it whole.

## Portfolio

The portfolio commands print `warning:` lines and marks such as `[implicit]`
and `[estimated]`. They are not errors: they declare the assumptions behind
the numbers. The most common ones:

| What appears | Cause | What to do |
| --- | --- | --- |
| `deposits ... (implicit X)` in `positions` and `performance`; `[implicit]` in `statement` | A purchase was recorded without enough cash balance, and Didi presumed a deposit of the difference on the same date. | If you want the faithful picture, record the real deposits (`aporte`): `didi portfolio add aporte 5000 --date 2024-03-01`. |
| `[estimated]` in `statement`; `estimated` in `income` | The distribution was estimated from the confirmed event and the position on the data-com, and not reported by you. | Record what actually arrived with `didi portfolio add provento_recebido TICKER --value V --date D` (`provento_recebido` is a distribution received); it replaces the corresponding estimate. |
| `last quote is from ... (N weekdays before ...); valued at that close` | The last quote of the instrument is older than the reference date. | Update the base. If the instrument stopped trading, the warning remains and the value is that of the last close. |
| `no quote in the base up to ...; not valued` | There is no quote of the instrument up to the reference date. | Import the missing period; check that the ticker or the ISIN is correct. |
| `some buys/sells came without fees; average cost excludes them` | Purchases or sales without reported costs. Didi never estimates costs. | Pass `--fees` on the movements, if you want the average cost with costs. |
| `income estimate(s) come from events of the generic type 'provento_dinheiro' ... credited GROSS` | The source did not say whether the distribution was a dividend or JCP (interest on equity, *juros sobre capital próprio*), and the estimate was credited at the gross value (`provento_dinheiro` is a cash distribution of unstated type). | Record the amount received with `provento_recebido`. |
| `bonus event ... declares no unit value: cost unchanged` | A bonus issue without a declared unit value: the shares come in at zero cost. | Record a `transferencia_entrada` (transfer in) with the assigned cost, as the message indicates. |

If the portfolio numbers changed without you having entered anything, compare
the revision: position, distributions and performance are derived on every
query and follow the quotes and the confirmed events of the base. More in
[Portfolio](portfolio.md).

## Frequent questions

### Does Didi recommend investments?

No. Didi does not recommend buying, selling or holding, and nothing it
returns is a buy or sell signal. It exposes facts (quotes, events) and derived
statistics (indicators, signals); screening applies criteria that you choose,
without ready-made lists. Any conclusion is yours and does not replace a
licensed professional. The decision and the reasons are in
[ADR-0001](../design/adr/0001-recomendacoes.md) (in Portuguese).

### Does Didi compute tax?

No. The portfolio provides inputs for your own work, such as
`didi portfolio sales` (sales by month and asset class, with the realized
result) and the average cost, but it does not assess the amount owed: it does
not know the totals across brokers, the exemptions or the offsetting of
losses. The average cost is that of the recorded portfolio, which only matches
the tax one if it contains all the positions of the same CPF (the Brazilian
individual taxpayer number). See
[ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md) (in Portuguese).

### Does the repository ship B3 data?

No. The repository contains only the code; the tests use synthetic files. You
download the COTAHIST files from B3 and import them on your machine, and the
data stays in your data directory (`~/.didi`).

### Can I expose Didi on the network?

By default, no. `didi serve` listens on `127.0.0.1:8777` and refuses an
address that is not loopback:

```
didi: httpapi: address is not loopback; pass --allow-remote to expose the API beyond this machine
```

With `--allow-remote` the address is accepted, but the API **has no
authentication**: anyone who can reach the address reads everything, including
your portfolio. If you really are going to expose it, add `--no-portfolio` to
serve only market data and put the API behind an access control of your own.
The API is read-only. The MCP server does not open a network port: it talks
over stdio with the client that started it. Details in [HTTP API](http-api.md).

## See also

- [Concepts and semantics](concepts.md)
- [Corporate events](events.md)
- [CLI reference](cli.md)
- [Portfolio](portfolio.md)
- [Backup and restore](backup.md)
