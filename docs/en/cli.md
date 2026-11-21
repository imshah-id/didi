# Command-line reference

**Language:** [Português](../pt/cli.md) · English

This page lists every `didi` command, with its synopsis, flags, default values and one example each. It serves those who administer the base (imports, events, backups) and those who query the data from the terminal or from scripts. To learn the workflow step by step, start with [Getting started](getting-started.md); the terms used here are explained in [Concepts](concepts.md).

## Conventions

```sh
didi [--data DIR] [--json | --csv [--locale L]] <command> [arguments] [command flags]
```

### Global flags

Global flags come **before** the command name (`didi --json status`, not `didi status --json`).

| Flag | Default | Meaning |
|---|---|---|
| `--data DIR` | `$DIDI_HOME` or, if the variable is not set, `~/.didi` | Data directory: database, original files and the `incoming` folder. |
| `--json` | off | Machine-readable output (indented JSON) instead of the column text. Applies to every command that produces a result. |
| `--csv` | off | CSV output on the series commands: `query`, `adjusted`, `latest`, `events list`, `indicators --rolling`, `signals`, `screen`, and on `portfolio positions`, `statement`, `income`, `sales`, `classes` and `performance --rolling`. If `--json` is also given, JSON wins. |
| `--locale L` | `en` | CSV dialect: `en` (comma as separator, decimal point) or `br` (semicolon as separator, decimal comma, CRLF line ending — opens directly in Excel or Google Sheets in Portuguese). |

### Flags and arguments

- Inside a command, flags can come before or after the positional arguments: `didi query PETR4 --from 2024-01-01` and `didi query --from 2024-01-01 PETR4` are equivalent.
- Flags accept one or two hyphens (`-from` and `--from`).
- Dates are always `YYYY-MM-DD` (the compact `YYYYMMDD` format is also accepted).
- `didi <command> -h` shows the command's flags; `didi -h` shows the list of commands.

### Instrument filters

Several commands accept the same two filters, named after the fields of the B3 file:

| Flag | Meaning |
|---|---|
| `--bdi` | `CODBDI`, B3's BDI code (its code for the kind of instrument/lot), which separates the trading segments of the same ticker (for example `02` = round lot). |
| `--market` | `TPMERC`, the market type (for example `010` = cash market). |

The same ticker can have more than one series in the base (one per combination of market and BDI). The analytical commands (`indicators`, `signals`, `compare`, `real`) require the filter to identify a single series; when there is more than one, pass `--bdi`.

### Base revision

Almost every output carries `revision N`: a counter that goes up on every change to the base (an import, a confirmed event, a portfolio movement). Pagination cursors are tied to the revision in which they were issued; if the base changes in the middle of a pagination, start the query over.

### Exit codes

| Code | When |
|---|---|
| `0` | Success. It is also the code of `didi -h`, `didi help`, `didi events -h`, `didi portfolio -h` and `didi rates -h`. |
| `1` | Execution error: the message goes to standard error as `didi: <message>` (with `--json`, as `{"error": "<message>"}`). Also when `import` or `update` finish with some file that failed. |
| `2` | Usage error: unknown command or subcommand, invalid flag, missing required argument, no command given. `didi <command> -h`, for the other commands, prints the command's flags and also exits with `2`. |

## Base administration

### `didi import`

Imports COTAHIST files (B3's historical quote series), in `.TXT` or `.ZIP`.

```sh
didi import [--no-keep] [--no-detect] <file>...
```

| Flag | Default | Meaning |
|---|---|---|
| `--no-keep` | off | Does not copy the source file into the data directory. By default the original is preserved. |
| `--no-detect` | off | Does not run the price-jump detector after the load. By default it runs once, at the end of the command (see `events detect`). |

Each file produces an import record. Lines identical to ones that already exist count as duplicated; lines that diverge from an observation already stored become **conflicts**: the existing data is kept and the decision is yours (see `conflicts` and `resolve`). If some file fails, the others are processed and the command exits with code `1`.

```sh
didi import ~/Downloads/COTAHIST_A2024.ZIP
```

Illustrative output:

```
ok   COTAHIST_A2024.ZIP #12 in 9.4s
     records 2600000 · accepted 2600000 · duplicated 0 · conflicted 0 · out of scope 0 · revision 13
```

### `didi update`

Imports the new files from an input folder and, optionally, downloads the missing daily files from B3.

```sh
didi update [dir] [--download] [--from D] [--max-days N] [--events] [--rates] [--no-detect]
```

`dir` is the input folder; without it, `incoming` inside the data directory is used (`~/.didi/incoming`). `COTAHIST*.ZIP` and `COTAHIST*.TXT` files already imported are skipped.

| Flag | Default | Meaning |
|---|---|---|
| `--download` | off | Downloads from B3 the daily files for the weekdays since the last observation in the base. |
| `--from D` | last observation | Start of the download window, **exclusive**. |
| `--max-days N` | `30` | Refuses to download more weekdays than this in one run. Above the limit, import a monthly or yearly file first. |
| `--events` | off | Also updates the corporate events from the CVM, the Brazilian securities regulator (indexes of the current and the previous year, new PDFs). Indexes and documents are downloaded only together with `--download`; without it, only the indexes and PDFs already on disk are imported. |
| `--rates` | off | Also updates the Banco Central reference series used in comparisons: CDI (the Brazilian interbank deposit rate) and IPCA (the official consumer price index). |
| `--no-detect` | off | Does not run the price-jump detector after the load. |

If the window exceeds `--max-days`, the command fails and suggests downloading `COTAHIST_A<year>.ZIP` or `COTAHIST_M<mm><year>.ZIP` manually into the input folder.

```sh
didi update --download --events --rates
```

### `didi status`

Shows a summary of the base: data directory, revision, coverage, staleness, imports, open conflicts and the portfolio block (counts and dates only, never amounts).

```sh
didi status
```

It has no flags. Illustrative output:

```
data dir      ~/.didi
revision      42
coverage      2020-01-02 → 2025-06-30 · 5200 instruments · 3100000 observations
freshness     last trading day in base is 1 weekday(s) before today (2025-07-01)
imports       18 (0 failed), last completed 2025-07-01T09:12:44Z
conflicts     0 open
portfolio     1 portfolio(s) · 24 movement(s) · 2023-02-10 → 2025-06-12
```

Staleness counts calendar weekdays; holidays are included in the count.

### `didi imports`

Lists the import history, from the most recent to the oldest.

```sh
didi imports [--status S] [--limit N] [--before ID]
```

| Flag | Default | Meaning |
|---|---|---|
| `--status` | all | `completed`, `failed` or `noop` (a file identical to one already imported). |
| `--limit` | `50` | Maximum number of rows (cap of 500). |
| `--before` | — | Only imports with an id lower than this one; this is how you paginate (`more: didi imports --before N`). |

```sh
didi imports --status failed
```

### `didi conflicts`

Lists the conflicts: observations from a new file that diverge from what is already stored for the same instrument and date.

```sh
didi conflicts [--import ID] [--all] [--limit N]
```

| Flag | Default | Meaning |
|---|---|---|
| `--import` | all | Only the conflicts raised by this import. |
| `--all` | off | Includes the conflicts already resolved (by default, only the open ones). |
| `--limit` | `100` | Maximum number of rows. |

Each conflict shows only the fields that differ, on the existing side and on the incoming side.

```sh
didi conflicts --import 12
```

### `didi resolve`

Decides open conflicts: accepts the incoming values or keeps the existing ones.

```sh
didi resolve (--accept-incoming | --keep-existing) (--import ID | --conflict IDS) --reason "reason"
```

| Flag | Default | Meaning |
|---|---|---|
| `--accept-incoming` | — | Replaces the stored observations with the incoming values. |
| `--keep-existing` | — | Keeps the stored observations and closes the conflicts. |
| `--import` | — | Resolves every open conflict raised by this import. |
| `--conflict` | — | Comma-separated conflict ids. |
| `--reason` | — | Reason; required, it stays in the audit trail. |

You must pick exactly one of the two decisions. If the conflict changed since it was listed, the command refuses and asks you to list again before deciding.

```sh
didi resolve --import 12 --accept-incoming --reason "yearly file corrected by B3"
```

### `didi backup`

Writes a consistent copy of the database and of the original files (it includes the portfolio).

```sh
didi backup <empty-directory>
```

It has no flags. The destination directory must not contain a database. The copy can be made while the base is in use. To restore, point `--data` at the copy or copy the directory back. Details in [Backup](backup.md).

```sh
didi backup /Volumes/externo/didi-2025-07-01
```

## Queries

### `didi search`

Searches instruments by ticker (prefix), short name (substring) or exact ISIN. The ISIN is the international code that identifies the instrument, for example `BRPETRACNPR6`.

```sh
didi search [text] [--market M] [--bdi B] [--limit N] [--cursor C] [--group-by G]
```

| Flag | Default | Meaning |
|---|---|---|
| `--market` | — | `TPMERC` filter, for example `010`. |
| `--bdi` | — | `CODBDI` filter, for example `02`. |
| `--limit` | `50` | Rows per page (cap of 500). |
| `--cursor` | — | Continues from the cursor printed on the previous page. |
| `--group-by` | — | Aggregates instead of listing: `codbdi`, `especi` or `codbdi,especi` (`especi` is the instrument's specification in the B3 file, such as `ON` or `PN`). |

```sh
didi search PETR --bdi 02
```

Illustrative output:

```
TICKER  MKT  BDI  NAME       SPEC    ISIN          FIRST       LAST        ROWS
PETR3   010  02   PETROBRAS  ON  N2  BRPETRACNOR9  2020-01-02  2025-06-30  1362
PETR4   010  02   PETROBRAS  PN  N2  BRPETRACNPR6  2020-01-02  2025-06-30  1362
2 of 2 matching · revision 42
```

### `didi query`

Raw daily series of a ticker, exactly as it came in the B3 file: nominal prices, with no adjustment for distributions (proventos), splits or inflation.

```sh
didi query <ticker> [--from D] [--to D] [--market M] [--bdi B] [--limit N] [--cursor C] [--all]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | start of the series | First date, inclusive. |
| `--to` | end of the series | Last date, inclusive. |
| `--market` | — | `TPMERC` filter. |
| `--bdi` | — | `CODBDI` filter. |
| `--limit` | `500` | Rows per page (cap of 5000). |
| `--cursor` | — | Continues from the cursor of the previous page. |
| `--all` | off | Follows the cursors until the series is exhausted. |

`didi query <ticker> --adjusted` is equivalent to `didi adjusted <ticker>` and accepts that command's flags.

Each row carries the currency (`CUR`) and the quotation factor (`FACTOR`, the file's `fatcot`): a factor of `1000` means the price is for a lot of one thousand units. A date without a row means "no observation in the base", not zero.

```sh
didi query PETR4 --from 2025-06-01 --to 2025-06-30 --bdi 02
```

### `didi adjusted`

Daily series adjusted for corporate events: splits, reverse splits, bonus issues and, in the default mode, cash distributions as well.

```sh
didi adjusted <ticker> [--from D] [--to D] [--mode all|stock] [--strict] [--market M] [--bdi B] [--limit N] [--cursor C] [--all]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | start of the series | First date, inclusive. |
| `--to` | end of the series | Last date, inclusive. |
| `--mode` | `all` | `all` applies share events and cash distributions (the usual "adjusted close"); `stock` applies only the events that change the number of shares. |
| `--strict` | off | Fails if some stretch cannot be adjusted. Without it, those stretches come out marked `(n/a)` and are listed in the footer. |
| `--market` | — | `TPMERC` filter. |
| `--bdi` | — | `CODBDI` filter. |
| `--limit` | `500` | Rows per page (cap of 5000). |
| `--cursor` | — | Continues from the cursor of the previous page. |
| `--all` | off | Follows the cursors to the end. |
| `--adjusted` | on | Exists only so that `didi query --adjusted` works; it changes nothing. |

The footer lists the events applied and the unadjustable stretches, with the reason. The adjusted series depends on the events confirmed in the base; see [Corporate events](events.md).

```sh
didi adjusted PETR4 --from 2024-01-01 --all
```

### `didi latest`

Latest observation of each ticker given.

```sh
didi latest <ticker>... [--market M] [--bdi B]
```

| Flag | Default | Meaning |
|---|---|---|
| `--market` | — | `TPMERC` filter. |
| `--bdi` | — | `CODBDI` filter. |

"Latest" means the latest one **imported**, not the latest one traded: check the `LAST DATE` column. Tickers missing from the base are listed as `not in the base`.

```sh
didi latest PETR4 VALE3 --bdi 02
```

### `didi coverage`

Tells you what the quotes base contains: instruments, observations, date range and count per period.

```sh
didi coverage [ticker] [--by year|month] [--market M] [--bdi B]
```

| Flag | Default | Meaning |
|---|---|---|
| `--by` | `year` | Granularity of the periods: `year` or `month`. |
| `--market` | — | `TPMERC` filter. |
| `--bdi` | — | `CODBDI` filter. |

With a ticker, it also shows the coverage of each series of that ticker. Check the coverage before concluding that a piece of data "does not exist": the base has only what was imported.

```sh
didi coverage PETR4 --by month
```

## Corporate events

`didi events <subcommand>` handles the events that change price or quantity: cash distributions (dividends; JCP, the interest on equity; fund distributions, or rendimentos), splits, reverse splits and bonus issues. The **data-com** (`com`) is the last day on which a buyer still gets the right to the event; the **ex date** (`ex`) is the first trading day without that right. The [Corporate events](events.md) guide explains the sources, the statuses and the review workflow; here you find the reference for the subcommands.

Event types: `dividendo` (dividend), `jcp` (interest on equity), `rendimento` (fund distribution), `provento_dinheiro` (cash whose type the source did not declare unambiguously), `desdobramento` (split), `grupamento` (reverse split), `bonificacao` (bonus issue). Statuses: `proposto` (proposed), `confirmado` (confirmed), `rejeitado` (rejected), `cancelado` (canceled).

### `didi events update`

Imports the CVM document indexes and the PDFs of the "Relatório de Proventos" (distributions report) published by the companies.

```sh
didi events update [--years A,B] [--no-fetch] [--limit N] [--retry-pending]
```

| Flag | Default | Meaning |
|---|---|---|
| `--years` | current and previous year | Years, comma-separated. |
| `--no-fetch` | off | Downloads nothing; imports only indexes and PDFs already on disk. |
| `--limit` | `0` (all) | Maximum number of documents processed in this run. |
| `--retry-pending` | off | Reprocesses the documents that were left pending (useful after a fix to the reader). |

```sh
didi events update --years 2024,2025
```

### `didi events list`

Lists events, by ticker, by ISIN or all of them.

```sh
didi events list [TICKER|ISIN] [--from D] [--to D] [--type T] [--status S] [--all] [--limit N] [--after ID]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | — | Data-com greater than or equal to this one. |
| `--to` | — | Data-com less than or equal to this one. |
| `--type` | all | Types, comma-separated. |
| `--status` | `confirmado` and `proposto` | Statuses, comma-separated. |
| `--all` | off | Includes rejected and canceled ones. |
| `--limit` | `200` | Maximum number of rows (cap of 5000). |
| `--after` | — | Only events with an id greater than this one (pagination). |

A 12-character argument starting with `BR` is treated as an ISIN; any other, as a ticker. In the `EX` column, an asterisk (`2025-05-02*`) marks an ex date derived from the base's trading calendar rather than given by the source. Amounts are gross, per unit.

```sh
didi events list PETR4 --from 2024-01-01 --type dividendo,jcp
```

### `didi events pending`

Lists the documents the reader could not interpret (`pending`) and the ones the source did not deliver (`unavailable`). It has no flags; it is equivalent to `didi events docs --pending`.

```sh
didi events pending
```

Distributions declared only in those documents are not in the base, which understates distributions and adjusted returns around those dates.

### `didi events docs`

Lists the source documents of the events.

```sh
didi events docs [--status S] [--pending] [--limit N]
```

| Flag | Default | Meaning |
|---|---|---|
| `--status` | all | `listed`, `imported`, `pending`, `superseded` or `unavailable`. |
| `--pending` | off | Only pending and unavailable ones. |
| `--limit` | `100` | Maximum number of rows. |

```sh
didi events docs --status superseded
```

### `didi events detect`

Runs the detector pass: it looks for price jumps between one day's close and the next day's open, records the new ones as proposals of share events (split, reverse split, bonus issue) and reclassifies every open detector proposal, storing type, factor and evidence. The proposals stay in the `proposto` status until you confirm or reject them; none is applied before that. The same pass runs on its own after `import`, after `update` and after every command that changes events.

```sh
didi events detect [TICKER] [--threshold X] [--tolerance X] [--min-obs N] [--bdi B]
```

| Flag | Default | Meaning |
|---|---|---|
| `--threshold` | `0.25` | Minimum relative jump between the close and the next open. |
| `--tolerance` | `0.04` | Maximum relative distance between the jump and a typical split, reverse-split or bonus-issue ratio. |
| `--min-obs` | `20` | Observations required **before** the jump. Nothing is required after it: a jump on the last trading day of the base is proposed at once. |
| `--bdi` | — | `CODBDI` filter. |

Without a ticker, it examines every instrument in the cash market; the odd-lot series (BDI 96) is examined only when the instrument has no other. The `NEW` column says whether the proposal is new or the jump already had a proposed, confirmed or rejected event: a rejected jump does not come back. The final summary counts the open proposals by evidence (see [Corporate events](events.md)).

```sh
didi events detect MGLU3
```

### `didi events confirm`

Confirms a proposed event, optionally correcting its type, factor or dates.

```sh
didi events confirm ID --reason "reason" [--type T] [--factor N/D] [--ex-date D] [--com-date D]
```

| Flag | Default | Meaning |
|---|---|---|
| `--reason` | — | Reason; required. |
| `--type` | the proposal's | Replaces the type. |
| `--factor` | the proposal's | `N/D`: new quantity = old quantity × N ÷ D. A split of 1 share into 2 is `2/1`; a reverse split of 10 shares into 1 is `1/10`. |
| `--ex-date` | the proposal's | Replaces the ex date. |
| `--com-date` | the proposal's | Replaces the data-com. |

```sh
didi events confirm 918 --reason "material fact notice of 2024-09-12" --factor 1/10
```

### `didi events reject`

Rejects a proposed event.

```sh
didi events reject ID --reason "reason"
```

| Flag | Default | Meaning |
|---|---|---|
| `--reason` | — | Reason; required. |

```sh
didi events reject 919 --reason "price jump with no corporate event"
```

### `didi events add`

Manually records a confirmed event.

```sh
didi events add --isin I --type T --com D (--value V | --factor N/D) [--ex D] [--approval D] [--payment D] --reason "reason"
```

| Flag | Default | Meaning |
|---|---|---|
| `--isin` | — | ISIN of the instrument (`BR...`). |
| `--type` | — | `dividendo`, `jcp`, `rendimento`, `provento_dinheiro`, `desdobramento`, `grupamento` or `bonificacao`. |
| `--com` | — | Data-com: last day with the right. |
| `--ex` | trading day after the data-com in the base | Ex date. |
| `--approval` | — | Approval date. |
| `--payment` | — | Payment date. |
| `--value` | — | Gross amount per unit (cash events). |
| `--factor` | — | `N/D`: new quantity = old × N ÷ D (share events). |
| `--reason` | — | Reason; required. |

```sh
didi events add --isin BRPETRACNPR6 --type dividendo --com 2022-05-23 --value 1.25 --payment 2022-06-20 --reason "notice to shareholders (example values)"
```

### `didi events replace`

Cancels event `ID` and records a corrected event in its place. The `ID` comes first; the flags are the same as for `events add`.

```sh
didi events replace ID --isin I --type T --com D (--value V | --factor N/D) [--ex D] [--approval D] [--payment D] --reason "reason"
```

```sh
didi events replace 4021 --isin BRPETRACNPR6 --type jcp --com 2022-05-23 --value 1.25 --reason "type corrected according to the notice"
```

### `didi events cancel`

Cancels an event. Nothing is deleted: the event moves to the `cancelado` status and no longer counts for adjustments and estimates.

```sh
didi events cancel ID --reason "reason"
```

| Flag | Default | Meaning |
|---|---|---|
| `--reason` | — | Reason; required. |

```sh
didi events cancel 4022 --reason "duplicate of row 4021 in a refiling"
```

### `didi events distinct`

Records that two similar confirmed events are **distinct** distributions, and not the refiling of the same corporate act. The pair then counts as reviewed and both stay confirmed.

```sh
didi events distinct ID_A ID_B --reason "what the documents show" [--withdraw]
```

| Flag | Default | Meaning |
|---|---|---|
| `--reason` | — | What the documents show; required. |
| `--withdraw` | off | Undoes an earlier `distinct` for this pair; the two events go back to being judged by the rules. |

```sh
didi events distinct 5120 5133 --reason "dividend and JCP approved at the same meeting, different amounts and natures"
```

### `didi events coverage`

Tells you what the events base contains: count by source, type and status, documents by status, range of com dates of the confirmed events, open proposals, events whose ISIN is not in the quotes base, refiled acts not yet settled, reviewed pairs and the known gaps of the sources.

```sh
didi events coverage
```

It has no flags. Read the `gap:` lines: they say what the sources do not cover. In particular, distributions of real-estate funds (FIIs), BDRs and ETFs have no automatic source; for those instruments, the absence of events means "not imported", not "paid nothing".

### `didi events dedup`

Cancels exact duplicates across documents and rows superseded by the refiling of the same act, and lists the pairs the rules do not decide.

```sh
didi events dedup [--dry-run]
```

| Flag | Default | Meaning |
|---|---|---|
| `--dry-run` | off | Reports what would be canceled and what would be left for review, without changing the base. |

Each pair left for review comes out on a `review ...` line. You resolve it by canceling one of the events (`didi events cancel`) or by declaring the two distinct (`didi events distinct`).

```sh
didi events dedup --dry-run
```

### `didi events import-csv`

Imports manual events, already confirmed, from a CSV. It is the path for what the open sources do not cover, such as FII fund distributions and distributions before October 2022.

```sh
didi events import-csv FILE.csv --reason "where the numbers come from"
```

| Flag | Default | Meaning |
|---|---|---|
| `--reason` | — | Origin of the numbers; required. |

Columns of the file (the first line is the header; case does not matter; comma or semicolon as separator):

| Column | Required | Content |
|---|---|---|
| `isin` or `codneg` | one of the two | ISIN or ticker of the instrument. |
| `type` | yes | Event type. |
| `com_date` | yes | Data-com. |
| `ex_date` | no | Ex date. |
| `payment_date` | no | Payment date. |
| `approval_date` | no | Approval date. |
| `value` or `factor` | one of the two | `value`: gross amount per unit (cash). `factor`: `N/D` (share events). |
| `note` | no | Free-form note. |

The file is validated in full before anything is written: one invalid line rejects the whole file. Reimporting an identical file changes nothing (`noop`), and lines that repeat an event already confirmed count as duplicates.

```sh
didi events import-csv rendimentos-2024.csv --reason "monthly reports from the fund administrator"
```

Example file:

```
codneg,type,com_date,payment_date,value,note
HGLG11,rendimento,2024-01-31,2024-02-16,1.10,January report (example value)
HGLG11,rendimento,2024-02-29,2024-03-14,1.10,February report (example value)
```

## Analytics

The commands in this section compute statistics derived from the base. None of them recommends buying, selling or holding: they state dated facts and the assumptions used ([ADR-0001](../design/adr/0001-recomendacoes.md) (in Portuguese)). The concepts are in [Indicators, benchmarks and real return](analytics.md) and in [Signals and screening](signals-and-screening.md).

### `didi indicators`

Total return, CAGR (compound annual growth rate), annualized volatility, maximum drawdown (the largest fall from peak to trough), extremes and moving averages of a ticker.

```sh
didi indicators <ticker> [--from D] [--to D] [--source adjusted|raw] [--mode all|stock] [--rolling] [--windows W] [--vol-window N] [--bdi B] [--market M]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | start of the series | First date, inclusive. |
| `--to` | end of the series | Last date, inclusive. |
| `--source` | `adjusted` | `adjusted` (series adjusted for events) or `raw` (nominal prices). |
| `--mode` | `all` | Adjustment mode when the source is `adjusted`: `all` or `stock`. |
| `--rolling` | off | Also prints the daily rows: return, cumulative return, drawdown, rolling volatility and simple (SMA) and exponential (EMA) averages. |
| `--windows` | `21,50,200` | Moving-average windows, in trading days. |
| `--vol-window` | `21` | Rolling-volatility window, in trading days. |
| `--bdi` | — | `CODBDI` filter; required when the ticker has more than one series. |
| `--market` | — | `TPMERC` filter. |

The `covered` line shows the stretch actually used, which can be shorter than the requested window. When an earlier stretch of the window could not be adjusted and was left out, `CLIPPED:` appears with the reason. `--csv` requires `--rolling` (the summary is a single record; for it, use `--json`).

```sh
didi indicators PETR4 --from 2024-01-01 --bdi 02
```

Illustrative output:

```
PETR4/010/02  PETROBRAS · source adjusted (mode all, 6 event(s)) · revision 42
covered       2024-01-02 → 2025-06-30 · 372 observations
price         28.412300 → 31.870000
total return  +12.17%   CAGR +8.01% a.a.
volatility    27.40% a.a. (daily log returns × √252)
max drawdown  -18.25% (2024-02-19 → 2024-06-12)
high / low    34.110000 (2025-02-20) / 26.030000 (2024-06-12)
best / worst  +5.10% (2024-11-22) / -9.80% (2024-03-08)
derived statistics; not net total return — see --json notes
```

### `didi signals`

Factual, dated conditions of a ticker: distance from the moving averages and from the 52-week extremes, returns by window, volatility, drawdown, distributions over the last 12 months.

```sh
didi signals <ticker> [--bdi B] [--market M]
```

| Flag | Default | Meaning |
|---|---|---|
| `--bdi` | — | `CODBDI` filter; required when the ticker has more than one series. |
| `--market` | — | `TPMERC` filter. |

Each signal comes out with its value, window, source and detail. The ones that could not be computed appear under `unavailable:` with the reason.

```sh
didi signals VALE3 --bdi 02
```

### `didi screen`

Lists the instruments whose signals meet the criteria **you** give. There are no ready-made lists and no built-in criteria ([PRD-F12](../design/PRD-F12-TRIAGEM.md) (in Portuguese), rule 2-A of ADR-0001).

```sh
didi screen [--where 'SIGNAL OP NUMBER']... [--order SIGNAL:asc|desc] [--limit N] [--cursor C] [--bdi B] [--market M] [--tickers A,B,C] [--max-stale-days N]
```

| Flag | Default | Meaning |
|---|---|---|
| `--where` | none | Criterion `SIGNAL OP NUMBER`, with `OP` one of `>=`, `<=`, `>`, `<`, `=`. Can be repeated; the criteria are joined by AND. |
| `--order` | alphabetical by ticker | Orders by a single signal, with an explicit direction: `SIGNAL:asc` or `SIGNAL:desc`. |
| `--limit` | `25` | Rows per page (maximum 100). |
| `--cursor` | — | Continues from a previous page. |
| `--bdi` | `02` (round lot); any when `--tickers` is given | `CODBDI` of the universe. |
| `--market` | `010` (cash market) | `TPMERC` of the universe. |
| `--tickers` | — | Restricts the universe to these tickers, comma-separated. |
| `--max-stale-days` | `5` | Drops instruments whose last observation is more than N weekdays away from the last trading day in the base. |

Signals accepted in `--where` and `--order`: `last_close`, `days_since_last_observation`, `median_volume_21d`, `distance_from_52w_high`, `distance_from_52w_low`, `at_52w_high`, `at_52w_low`, `return_21d`, `return_63d`, `return_126d`, `return_252d`, `return_ytd`, `distance_from_sma_21`, `distance_from_sma_50`, `distance_from_sma_200`, `realized_volatility_21d`, `realized_volatility_63d`, `drawdown_from_peak`, `trailing_distributions_12m`, `distributions_count_12m`, `trailing_yield_12m`.

Ratios are fractions: `0.06` is 6%. Each criterion compares one signal with one number; there are no formulas and no comparison between signals. The output declares the universe examined, how many instruments meet the criteria and how many could not be evaluated (and why) — these count neither as "passed" nor as "failed".

In the example below, the thresholds only illustrate a criterion chosen by whoever is querying:

```sh
didi screen --where 'median_volume_21d>=1000000' --where 'trailing_yield_12m>=0.06' --order trailing_yield_12m:desc --limit 20
```

### `didi compare`

Compares an asset with a benchmark on the dates they have in common: returns, excess, beta and correlation.

```sh
didi compare <ticker> [--benchmark B] [--from D] [--to D] [--source adjusted|raw] [--bdi B] [--market M]
```

| Flag | Default | Meaning |
|---|---|---|
| `--benchmark` | `BOVA11` | `CDI`, `SELIC` or a ticker present in the base. ETFs serve as proxies for indices: `BOVA11` ≈ Ibovespa; also `SMAL11`, `IVVB11`. |
| `--from` | common start | First date, inclusive. |
| `--to` | common end | Last date, inclusive. |
| `--source` | `adjusted` | Asset side: `adjusted` or `raw`. |
| `--bdi` | — | `CODBDI` filter of the asset. |
| `--market` | — | `TPMERC` filter of the asset. |

`CDI` and `SELIC` require the Banco Central series in the base (`didi rates update`); a ticker as benchmark requires its quotes to be imported.

```sh
didi compare ITUB4 --benchmark CDI --from 2023-01-01
```

### `didi rates`

Banco Central reference series (CDI, SELIC, IPCA), used in comparisons and in the real return.

```sh
didi rates update [--series S]
didi rates coverage
```

| Subcommand | Flag | Default | Meaning |
|---|---|---|---|
| `update` | `--series` | `CDI,IPCA` | Series to fetch, comma-separated: `CDI`, `SELIC`, `IPCA`. |
| `coverage` | — | — | Lists the series present in the base, with first and last date and number of points. It has no flags. |

The update is incremental and can be repeated with no side effect.

```sh
didi rates update --series CDI,SELIC,IPCA
```

### `didi real`

Nominal return of a ticker against the return deflated by the IPCA, in whole months.

```sh
didi real <ticker> [--from D] [--to D] [--source adjusted|raw] [--series S] [--bdi B] [--market M]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | start of the series | First date, inclusive. |
| `--to` | end of the series | Last date, inclusive. |
| `--source` | `adjusted` | Nominal side: `adjusted` or `raw`. |
| `--series` | `IPCA` | Deflator series. |
| `--bdi` | — | `CODBDI` filter. |
| `--market` | — | `TPMERC` filter. |

The window is clipped to the last month of inflation published in the base; when that happens, the `CLIPPED:` line says why. The calculation is `real = (1 + nominal) ÷ (1 + inflation) − 1`, gross, with no tax and no reinvestment.

```sh
didi real PETR4 --from 2021-01-01 --to 2024-12-31
```

## Portfolio

`didi portfolio <subcommand>` keeps the movements **you** recorded and derives from them positions, average cost, cash, distributions and performance. It is not broker data and not a tax computation ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md) (in Portuguese)). The [Portfolio](portfolio.md) guide explains the model; here you find the reference.

The subcommands `add`, `import`, `movements`, `positions`, `statement`, `income`, `performance`, `sales` and `classes` accept `--portfolio NAME`. Without it, the `principal` (main) portfolio is used, created on first use. The subcommands `create`, `list`, `cancel` and `class` do not have this flag.

### `didi portfolio create`

Creates a named portfolio.

```sh
didi portfolio create NAME [--desc D]
```

| Flag | Default | Meaning |
|---|---|---|
| `--desc` | — | Description. |

```sh
didi portfolio create previdencia --desc "long term"
```

### `didi portfolio list`

Lists the portfolios with the movement count and the dates of the first and the last one. It has no flags.

```sh
didi portfolio list
```

### `didi portfolio add`

Records a movement. The shape of the arguments depends on the type:

```sh
didi portfolio add compra|venda|subscricao TICKER QTY @ PRICE --date D [flags]
didi portfolio add transferencia_entrada TICKER QTY --value COST --date D [flags]
didi portfolio add transferencia_saida TICKER QTY --date D [flags]
didi portfolio add venda_fracao TICKER --event ID --value V --date D [flags]
didi portfolio add provento_recebido TICKER --value V --date D [flags]
didi portfolio add aporte|retirada AMOUNT --date D [flags]
```

| Type | What it records |
|---|---|
| `compra` (buy), `venda` (sale), `subscricao` (subscription) | A trade with quantity and price. The `@` is optional. |
| `transferencia_entrada` (transfer in) | Custody coming in, with the acquisition cost in `--value`. |
| `transferencia_saida` (transfer out) | Custody going out. |
| `venda_fracao` (fraction sale) | Amount received in the auction of the fraction left by the share event `--event`. |
| `provento_recebido` (distribution received) | What was actually credited; it replaces the estimate for that date. |
| `aporte` (deposit), `retirada` (withdrawal) | Explicit cash coming in or going out. |

| Flag | Default | Meaning |
|---|---|---|
| `--date` | — | Trade date; required. |
| `--fees` | — | Brokerage and exchange fees, as informed. When absent, they are marked as not informed; they are never estimated. |
| `--value` | — | Cash amount (`aporte`, `retirada`, `provento_recebido`, `venda_fracao`) or cost (`transferencia_entrada`). |
| `--isin` | — | ISIN in place of the ticker. |
| `--event` | — | Id of the share event (`venda_fracao`). |
| `--account` | — | Broker or account. |
| `--note` | — | Free-form note. |
| `--reason` | — | Audit note. |
| `--portfolio` | `principal` | Portfolio name. |

Numbers accept a decimal point or a decimal comma. The whole book is recomputed on every record: a movement that would make it inconsistent (for example, a sale above the position) is refused and nothing is written. Buys without a cash balance generate an **implicit** deposit, declared in the outputs.

```sh
didi portfolio add compra PETR4 100 @ 36.50 --date 2024-03-05 --fees 4.90
```

### `didi portfolio cancel`

Cancels a movement. Nothing is deleted: the book is recomputed without it.

```sh
didi portfolio cancel ID --reason "reason"
```

| Flag | Default | Meaning |
|---|---|---|
| `--reason` | — | Reason; required. |

```sh
didi portfolio cancel 17 --reason "entered twice"
```

### `didi portfolio import`

Imports movements from a file.

```sh
didi portfolio import FILE [--format didi|b3] [--with-trades] [--portfolio P] [--reason R]
```

| Flag | Default | Meaning |
|---|---|---|
| `--format` | `didi` | `didi`: CSV with the columns `date,type,isin\|codneg,quantity,price,fees,value,account,note,event_id`. `b3`: statement from B3's Área do Investidor (xlsx or csv), either "Negociação" (trading) or "Movimentação" (account activity); the kind is recognized by the header. |
| `--with-trades` | off | "Movimentação" statement: records the "Transferência - Liquidação" lines as `compra`/`venda` on the settlement date. |
| `--reason` | — | Where the file comes from (audit trail). |
| `--portfolio` | `principal` | Portfolio name. |

In the `b3` format, the "Negociação" statement becomes buys and sales (without fees, which the statement does not carry). The "Movimentação" statement becomes distributions received, transfers out and fraction auctions; share events and settlements are checked against the base, and not written. The output lists the lines skipped (`skipped:`), the ones reconciled (`reconciled:`) and the warnings. Reimporting the same file duplicates nothing.

```sh
didi portfolio import negociacao-2024.xlsx --format b3 --reason "statement from the Área do Investidor"
```

### `didi portfolio movements`

Lists the movements as they were recorded.

```sh
didi portfolio movements [--from D] [--to D] [--all] [--portfolio P]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | — | First date. |
| `--to` | — | Last date. |
| `--all` | off | Includes the canceled ones. |
| `--portfolio` | `principal` | Portfolio name. |

```sh
didi portfolio movements --from 2024-01-01
```

### `didi portfolio positions`

Positions, average cost, market value, cash and flows on a date.

```sh
didi portfolio positions [--at D] [--portfolio P]
```

| Flag | Default | Meaning |
|---|---|---|
| `--at` | last observation in the base | Reference date. |
| `--portfolio` | `principal` | Portfolio name. |

The average cost is the portfolio's, not necessarily the tax one. The footer separates estimated and recorded distributions, implicit deposits and events applied, and lists warnings (stale quote, fees not informed).

```sh
didi --csv --locale br portfolio positions --at 2024-12-30
```

### `didi portfolio statement`

Chronological statement: movements, events applied, distributions and flows, with the running cash balance.

```sh
didi portfolio statement [--from D] [--to D] [--portfolio P]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | — | First date. |
| `--to` | last observation in the base | Last date. |
| `--portfolio` | `principal` | Portfolio name. |

Lines marked `[implicit]` are implicit deposits; `[estimated]` are estimated distributions.

```sh
didi portfolio statement --from 2024-01-01 --to 2024-12-31
```

### `didi portfolio income`

Distributions of the portfolio: the estimated ones (confirmed events × position on the data-com) and the recorded ones, with gross, IRRF (the withholding tax) and net.

```sh
didi portfolio income [--from D] [--to D] [--by month|type|isin] [--portfolio P]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | — | First credit date. |
| `--to` | last observation in the base | Last credit date. |
| `--by` | no grouping | Groups by `month`, `type` or `isin`. |
| `--portfolio` | `principal` | Portfolio name. |

The `STATUS` column distinguishes `estimated`, `recorded` and `superseded` (an estimate replaced by a `provento_recebido`). Dividends and fund distributions come out gross; only JCP has IRRF deducted.

```sh
didi portfolio income --from 2024-01-01 --by month
```

### `didi portfolio performance`

Performance of the portfolio: TWR (time-weighted return, which neutralizes deposits and withdrawals), MWR (money-weighted return, an XIRR-style annual rate), CAGR, volatility, drawdown and the components of the result.

```sh
didi portfolio performance [--from D] [--to D] [--benchmark B] [--real] [--rolling] [--cash-mode implicit|none] [--portfolio P]
```

| Flag | Default | Meaning |
|---|---|---|
| `--from` | first movement | First date. |
| `--to` | last observation in the base | Last date. |
| `--benchmark` | none | `CDI`, `SELIC` or a ticker in the base (`BOVA11` ≈ Ibovespa). |
| `--real` | off | Deflates the TWR by the IPCA (whole months). |
| `--rolling` | off | Prints the daily rows: value, flow, return, index, drawdown. |
| `--cash-mode` | `implicit` | `implicit`: measures positions + cash, with the implicit deposits as flows. `none`: measures the assets only. |
| `--portfolio` | `principal` | Portfolio name. |

Cash yields 0%. `--csv` requires `--rolling`.

```sh
didi portfolio performance --from 2024-01-01 --benchmark CDI --real
```

### `didi portfolio sales`

Sales in a period, by month and by asset class, with the realized result. It is input for your own tax work, not a tax computation.

```sh
didi portfolio sales [--year Y | --from D --to D] [--portfolio P]
```

| Flag | Default | Meaning |
|---|---|---|
| `--year` | — | Calendar year (an alternative to `--from`/`--to`). |
| `--from` | — | First trade date. |
| `--to` | last observation in the base | Last trade date. |
| `--portfolio` | `principal` | Portfolio name. |

In the output, `*` after the class indicates a class pinned by you, and `?` after the fees indicates fees not informed.

```sh
didi portfolio sales --year 2024
```

### `didi portfolio classes`

Shows the asset class of each ISIN in the book and how it was decided: by the rule (the instrument's history of `especi` and BDI) or by an override of yours.

```sh
didi portfolio classes [--portfolio P]
```

| Flag | Default | Meaning |
|---|---|---|
| `--portfolio` | `principal` | Portfolio name. |

The class `cota` (fund unit) means the base cannot tell which kind of fund unit it is; pin it with `didi portfolio class`.

```sh
didi portfolio classes
```

### `didi portfolio class`

Shows, pins or unpins the class of an instrument.

```sh
didi portfolio class TICKER|ISIN [CLASS] [--note N] [--unset]
```

| Flag | Default | Meaning |
|---|---|---|
| `--note` | — | Reason; it is stored with the override. |
| `--unset` | off | Removes the override and goes back to the class given by the rule. |

Without `CLASS`, it only shows. Accepted classes: `acao` (share), `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota`, `direito` (right), `recibo` (receipt), `bonus`, `desconhecida` (unknown).

```sh
didi portfolio class HGLG11 fii --note "real-estate fund, according to its bylaws"
```

## Servers

### `didi serve`

Starts the read-only JSON API on `http://127.0.0.1:8777/v1`. Routes and parameters are in [HTTP API](http-api.md).

```sh
didi serve [--addr ADDRESS] [--allow-remote] [--no-portfolio]
```

| Flag | Default | Meaning |
|---|---|---|
| `--addr` | `127.0.0.1:8777` | Listen address. |
| `--allow-remote` | off | Allows an address that is not loopback. The API **has no authentication**. |
| `--no-portfolio` | off | Does not expose the portfolio routes. |

With `--allow-remote` and without `--no-portfolio`, the server warns that your portfolio will be accessible to anyone who can reach the address.

```sh
didi serve --no-portfolio
```

### `didi mcp`

Serves the MCP (Model Context Protocol) server over standard input and output, for clients such as AI assistants. Tools and setup are in [MCP server](mcp.md).

```sh
didi mcp [--no-portfolio]
```

| Flag | Default | Meaning |
|---|---|---|
| `--no-portfolio` | off | Does not expose the portfolio tools. |

```sh
didi mcp --no-portfolio
```

## Version

### `didi version`

Prints the version and exits. It does not open the data directory.

```sh
didi version
```

## See also

- [Getting started](getting-started.md)
- [Concepts](concepts.md)
- [Corporate events](events.md)
- [Portfolio](portfolio.md)
- [HTTP API](http-api.md)
