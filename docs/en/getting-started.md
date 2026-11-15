# Getting started

**Language:** [Português](../pt/getting-started.md) · English

This guide takes you from nothing to a working base (the local database):
installing Didi, importing your first B3 quotes file, running the first
queries, keeping the base up to date and loading corporate events and
reference rates. It is for people who have never used Didi and want to reach
an adjusted series and a set of indicators in a few minutes.

## Requirements

- **Go 1.27.2 or newer** (the version declared in the project's `go.mod`).
- **No C compiler.** Didi is pure Go, without CGO; the database is SQLite in a
  single file, accessed through a driver written in Go.
- Internet access only to download files: Didi queries only the local base.
  The repository does not ship B3 data; you import your own.

## Installation

```sh
go install github.com/phbpx/didi/cmd/didi@latest
```

Or, from a clone of the repository:

```sh
git clone https://github.com/phbpx/didi.git
cd didi
go build -o didi ./cmd/didi
```

Check it:

```sh
didi version
didi -h
```

`didi -h` lists the commands; `didi <command> -h` shows the flags of each one.

## Where the data lives

Everything Didi stores lives in a single data directory, chosen in this
order:

1. `--data DIR`, if you pass the flag;
2. the `$DIDI_HOME` environment variable, if it is set;
3. `~/.didi`.

The directory is created on first use. Inside it:

| Path | Contents |
| --- | --- |
| `didi.db` | The SQLite base: quotes, instruments, imports, conflicts, events, reference series and portfolio. |
| `originals/` | A copy of each imported file, so that every quote can be traced back to its origin. |
| `incoming/` | The inbox folder read by `didi update`; automatic downloads also land here. |

`--data`, `--json`, `--csv` and `--locale` are **global flags**: they come
before the command name.

```sh
didi --data /tmp/test-base status
```

## Import the first file

Didi reads **COTAHIST** files, the historical quote series that B3 publishes.
Download one of them manually from b3.com.br (the historical quotes page).
There are three kinds:

| Kind | File name | Contents |
| --- | --- | --- |
| Annual | `COTAHIST_A2024.ZIP` | Every trading day of a year. |
| Monthly | `COTAHIST_M032026.ZIP` | Every trading day of a month (month and year). |
| Daily | `COTAHIST_D02032026.ZIP` | One trading day (day, month and year). |

To begin with, an annual file is the most practical. Import the ZIP as it
came (there is no need to extract it; TXT files are also accepted):

```sh
didi import ~/Downloads/COTAHIST_A2024.ZIP
```

Illustrative output:

```
ok   COTAHIST_A2024.ZIP (COTAHIST.2024, generated 2024-12-30) #1 in 9.8s
     records 3400000 · accepted 1700000 · duplicated 0 · conflicted 0 · out of scope 1700000 · revision 1
```

| Counter | Meaning |
| --- | --- |
| `records` | Quote records read from the file. |
| `accepted` | New observations written to the base. |
| `duplicated` | Observations that already existed with identical values. |
| `conflicted` | Observations that already existed with **different** values: the existing data is kept and the conflict is recorded (see [Troubleshooting](troubleshooting.md#import-conflicts)). |
| `out of scope` | Records from markets Didi does not store (only the cash market, *mercado à vista*, goes in). |
| `revision` | The base revision after the import. |

The four counters always add up to the total number of records. You can pass
several files at once; importing the same file again changes nothing (the
import shows up as `noop`). By default the file is copied to `originals/`;
`--no-keep` skips the copy.

## Check the state of the base

```sh
didi status
```

Illustrative output:

```
data dir      /home/you/.didi
revision      1
coverage      2024-01-02 → 2024-12-30 · 2500 instruments · 1700000 observations
freshness     last trading day in base is 12 weekday(s) before today (2025-01-15)
imports       1 (0 failed), last completed 2025-01-15T10:02:11Z
conflicts     0 open
hint: didi update --download
portfolio     no movements (didi portfolio add ...)
```

The `freshness` line says how many business days separate the last trading
day in the base from today. The count is of weekdays and includes holidays;
that is why a small value does not always mean data is missing.

## First queries

Find an instrument by ticker, name or ISIN (the international code of the
instrument):

```sh
didi search petr
didi search petr --bdi 02        # round lot only
didi search --group-by codbdi    # how many instruments per BDI code
```

BDI is B3's code for the kind of instrument/lot; `02` is the round lot
(*lote-padrão*).

Read the daily series of a ticker:

```sh
didi query PETR4 --from 2024-01-01 --to 2024-03-31
```

Illustrative output:

```
DATE        TICKER  BDI  CUR  FACTOR  OPEN   HIGH   LOW    CLOSE  TRADES  QTY       VOLUME
2024-01-02  PETR4   02   R$   1       37.10  37.90  37.05  37.78  41000   28000000  1050000000.00
2024-01-03  PETR4   02   R$   1       37.80  38.95  37.70  38.90  52000   49000000  1890000000.00
...
62 rows · revision 1 · prices are nominal/unadjusted
```

The series comes in pages of 500 rows; when there are more, the output
carries a `more: --cursor ...` line. Use `--all` to walk through everything at
once. The `CUR` (currency) and `FACTOR` (quotation factor) columns apply per
row: see [Concepts](concepts.md).

The latest observation of one or more tickers:

```sh
didi latest PETR4 VALE3
```

"Latest" is the latest **imported**, not the latest traded: the output itself
repeats this warning.

What the base contains, as a whole or for one ticker:

```sh
didi coverage
didi coverage PETR4 --by month
```

## Keep the base up to date

There are two ways.

**Manual.** Download the new files, put them in `~/.didi/incoming` and run:

```sh
didi update
```

The command imports every `COTAHIST*.ZIP` or `COTAHIST*.TXT` in the folder
that is not yet in the base (the comparison is by file content, not by name).
To read from another folder, pass it as an argument: `didi update ~/Downloads`.

**With download.** With `--download`, before importing, Didi fetches from B3
the daily file of each business day since the last observation:

```sh
didi update --download
```

Before you use it, know that:

- Downloading is **optional**: nothing is downloaded without the flag.
- Requests are sequential, with a pause between them and an identified
  `User-Agent`. B3 restricts automated collection on the historical quotes
  page; the intended use is personal, equivalent to downloading the files by
  hand.
- A business day without a file (a holiday, or a file not yet published)
  shows up as `not available`, not as an error. The days without observations
  in the roughly ten days before the last trading day are also checked again,
  to pick up files published late.
- If more than 30 business days are missing, the command refuses and suggests
  importing a monthly or annual file. The limit changes with `--max-days`; the
  start of the window, with `--from YYYY-MM-DD`.

Illustrative output:

```
window: 3 weekday(s) after 2026-03-02 · downloaded 2 · not available 1 (COTAHIST_D05032026.ZIP)
ok   COTAHIST_D03032026.ZIP (COTAHIST.2026, generated 2026-03-03) #8 in 210ms
     records 9000 · accepted 4600 · duplicated 0 · conflicted 0 · out of scope 4400 · revision 8
ok   COTAHIST_D04032026.ZIP (COTAHIST.2026, generated 2026-03-04) #9 in 205ms
     records 9100 · accepted 4650 · duplicated 0 · conflicted 0 · out of scope 4450 · revision 9
accepted 9250 · conflicted 0 · failed 0 · base revision 9
```

## Load corporate events and rates

COTAHIST quotes are nominal. To get series adjusted for distributions
(*proventos*) and splits (*desdobramentos*), and to compare against CDI (the
Brazilian interbank deposit rate) or inflation, load two more sources.

**Corporate events**, from the Open Data Portal of the CVM (Comissão de
Valores Mobiliários, the Brazilian securities regulator):

```sh
didi events update
```

The command downloads the document indexes for the current and the previous
year, reads the new distribution reports and writes the events.
`--years 2023,2024` picks other years. Then:

```sh
didi events list PETR4     # confirmed and proposed events of the ticker
didi events coverage       # what the events base has and the known gaps
```

The automatic source covers cash distributions of companies since October
2022. Real-estate funds (FIIs, *fundos imobiliários*), BDRs and ETFs have no
automatic source, and splits and reverse splits (*grupamentos*) depend on
manual confirmation: the [Events](events.md) guide explains each case.

**Reference rates**, from the Banco Central:

```sh
didi rates update                       # CDI and IPCA
didi rates update --series CDI,SELIC,IPCA
didi rates coverage
```

IPCA is the official consumer price index.

**Everything at once.** `didi update` accepts `--events` and `--rates` to run
the three updates in one command:

```sh
didi update --download --events --rates
```

With `--events`, the CVM documents are only downloaded when `--download` is
also present; without it, the command processes only what is already on disk.
`--rates` updates CDI and IPCA.

## First adjusted series and indicators

With events loaded, ask for the adjusted series:

```sh
didi adjusted PETR4 --from 2024-01-01
```

Illustrative output:

```
DATE        TICKER  CLOSE  FACTOR        ADJ CLOSE  ADJ OPEN   ADJ HIGH   ADJ LOW    QTY       ADJ QTY
2024-01-02  PETR4   37.78  0.8500000000  32.113000  31.535000  32.215000  31.492500  28000000  28000000
...
250 rows · mode all · revision 12 · 6 event(s) applied
  event #101 provento_dinheiro BRPETRACNPR6 ex 2024-04-26 value 1.04000000000 factor -
```

The `CLOSE` column is the traded price; `ADJ CLOSE` is the price adjusted
backward by the events listed in the footer (`provento_dinheiro` is a cash
distribution). `--mode stock` applies only the events that change the number
of shares (split, reverse split, bonus issue, *bonificação*), leaving cash
distributions out. `didi query PETR4 --adjusted` is the same command.

Indicators derived from the series (adjusted, by default):

```sh
didi indicators PETR4 --from 2023-01-01
```

Illustrative output:

```
PETR4/010/02  PETROBRAS · source adjusted (mode all, 9 event(s)) · revision 12
covered       2023-01-02 → 2024-12-30 · 497 observations
price         18.500000 → 36.200000
total return  +95.68%   CAGR +40.10% a.a.
volatility    28.40% a.a. (daily log returns × √252)
max drawdown  -17.30% (2023-03-06 → 2023-03-23)
high / low    38.900000 (2024-02-19) / 17.900000 (2023-01-04)
best / worst  +6.10% (2023-05-17) / -7.80% (2024-03-08)
derived statistics; not net total return — see --json notes
```

The numbers above are made up. Indicators are statistics computed on the fly,
not source data; `--source raw` uses the nominal series and `--rolling` prints
the daily rows with moving averages. The
[Indicators and benchmarks](analytics.md) guide describes each measure.

## Connect an assistant (MCP)

`didi mcp` serves the base, read-only, to assistants that speak MCP (Model
Context Protocol), over stdio. In Claude Code:

```sh
claude mcp add didi -- /path/to/didi mcp
```

In Claude Desktop, in `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "didi": { "command": "/path/to/didi", "args": ["mcp"] }
  }
}
```

The portfolio tools are on by default; `didi mcp --no-portfolio` hides them.
The list of tools, parameters and warnings is in [MCP](mcp.md).

## Output formats

| Flag | Effect | Where it applies |
| --- | --- | --- |
| `--json` | Structured output, with revision and notes. | All commands. |
| `--csv` | CSV. | `query`, `adjusted`, `latest`, `events list`, `indicators --rolling`, `signals`, `screen`; in the portfolio, `positions`, `statement`, `income`, `sales`, `classes` and `performance --rolling`. |
| `--locale br` | CSV with `;` as the separator and a decimal comma, which Excel and Google Sheets in Portuguese open directly. The default is `en` (comma and period). | Together with `--csv`. |

Since they are global flags, they come before the command:

```sh
didi --json latest PETR4
didi --csv --locale br adjusted PETR4 --from 2024-01-01 --all > petr4.csv
```

## Next steps

- [Concepts and semantics](concepts.md): what the numbers mean and what they
  do not say. Read it before drawing conclusions from a series.
- [CLI reference](cli.md): every command and flag.
- [Corporate events](events.md): sources, gaps, split detection, manual
  entries.
- [Indicators, benchmarks and real return](analytics.md) and
  [Signals and screening](signals-and-screening.md).
- [Portfolio](portfolio.md): record movements and derive position,
  distributions and performance.
- [MCP](mcp.md), [HTTP API](http-api.md) and [Go package](go-package.md): the
  other ports of access.
- [Backup and restore](backup.md): how to keep the base safe.

## See also

- [Troubleshooting and frequent questions](troubleshooting.md)
- [Data sources](data-sources.md)
- [Architecture](architecture.md)
- [Project PRD](../design/PRD.md) (in Portuguese)
