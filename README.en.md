# <img src="docs/assets/didi-logo.png" alt="Didi" width="240">

**Language:** [Português](README.md) · English

[![CI](https://github.com/phbpx/didi/actions/workflows/ci.yml/badge.svg)](https://github.com/phbpx/didi/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/phbpx/didi/pkg/didi.svg)](https://pkg.go.dev/github.com/phbpx/didi/pkg/didi)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Didi keeps, on your own machine, a base of historical quotes from B3 (the
Brazilian stock exchange), distributions and corporate events from the CVM
(the Brazilian securities regulator) and reference rates from Banco Central,
and exposes it through a command line, an MCP server for AI assistants, a
local HTTP API and a Go package.

The idea is simple: when you ask an assistant "how did PETR4 do since 2023
against the CDI?", it should answer from data you control and can check, with
dates and provenance, not from memory.

```sh
didi import ~/Downloads/COTAHIST_A2025.ZIP     # a file downloaded from B3
didi update --download --events --rates        # keeps quotes, events and rates current
didi compare PETR4 --benchmark CDI --from 2023-01-01
didi mcp                                       # MCP server for your assistant
```

## What it does

- **Daily quotes** for the whole B3 cash market (shares, units, real-estate
  funds, ETFs, BDRs, odd lots), imported from COTAHIST files, with atomic and
  idempotent loading and the origin of every row.
- **Corporate events**: dividends and interest on equity (JCP) read from CVM
  filings, splits and reverse splits proposed by a detector and confirmed by
  you, and the **adjusted series** recomputed from them.
- **Indicators**: return, CAGR, volatility, drawdown and moving averages;
  comparison with CDI, SELIC and ETFs; real return deflated by the IPCA.
- **Signals and screening**: dated factual conditions of an instrument
  (distance from the 52-week high, trailing 12-month yield...) and the list
  of instruments that satisfy **your own** criteria.
- **Portfolio** (optional): you record purchases and sales; positions,
  average cost, income and performance are derived on every query.
- **Four ports, one core**: CLI, MCP server, local HTTP API and Go package,
  with the same contracts.

## What it does not do

- **It does not recommend.** Didi returns facts and derived statistics, with
  date, window and source. It does not say what to buy or sell, does not
  score and does not rank by merit; the tools tell the assistant so. The
  reasoning is in [ADR-0001](docs/design/adr/0001-recomendacoes.md) (in
  Portuguese).
- **It does not compute tax.** The portfolio exposes the inputs (sales by
  month and asset class, average cost, result), not the amount due
  ([ADR-0002](docs/design/adr/0002-carteira-custo-caixa-imposto.md), in
  Portuguese).
- **It ships no data.** The repository and the binary contain no quotes and
  no documents. You import or download the data from the public sources onto
  your machine and are responsible for how you use it. See
  [Data sources, limits and legal notice](docs/en/data-sources.md).
- **No real time, no intraday**, and it places no orders.

## Installation

You need [Go](https://go.dev/dl/) at the version stated in
[`go.mod`](go.mod). There is no CGO and no other dependency: the database is
a single SQLite file.

```sh
go install github.com/phbpx/didi/cmd/didi@latest
```

Or from source:

```sh
git clone https://github.com/phbpx/didi.git
cd didi
go build -o didi ./cmd/didi
```

Data lives in `~/.didi` (or `$DIDI_HOME`, or wherever `--data` points).

## Getting started

```sh
# 1. Download a historical quotes file (COTAHIST) from the B3 website and import it
didi import ~/Downloads/COTAHIST_A2025.ZIP

# 2. See what the base holds
didi status
didi search petr
didi query PETR4 --from 2025-01-01 --to 2025-03-31

# 3. Load corporate events and reference rates
didi events update
didi rates update

# 4. Ask questions
didi adjusted PETR4 --from 2025-01-01
didi indicators PETR4 --from 2023-01-01
didi signals PETR4
```

The [Getting started](docs/en/getting-started.md) guide walks through this
slowly, including the daily update.

## With an assistant (MCP)

The MCP server is read-only and talks over standard input and output.

```sh
claude mcp add didi -- /path/to/didi mcp
```

For Claude Desktop and other clients, and for the list of tools, see
[MCP server for assistants](docs/en/mcp.md). The portfolio tools are on by
default; `didi mcp --no-portfolio` hides them.

## Documentation

| Guide | What for |
| --- | --- |
| [Getting started](docs/en/getting-started.md) | From zero to a working base |
| [Concepts and semantics](docs/en/concepts.md) | How to read results without fooling yourself |
| [Corporate events and adjusted series](docs/en/events.md) | Distributions, splits, duplicates and review |
| [Indicators, benchmarks and real return](docs/en/analytics.md) | Return, risk, CDI, IPCA |
| [Signals and screening](docs/en/signals-and-screening.md) | Factual conditions and search by criteria |
| [Portfolio](docs/en/portfolio.md) | Movements, positions, income, performance |
| [MCP server](docs/en/mcp.md) | Connecting assistants and the tool reference |
| [CLI reference](docs/en/cli.md) | Every command and option |
| [HTTP API](docs/en/http-api.md) | Routes, parameters and errors |
| [Go package](docs/en/go-package.md) | Using the core in your own program |
| [Data sources and legal notice](docs/en/data-sources.md) | Where each piece of data comes from and what is missing |
| [Backup and restore](docs/en/backup.md) | A consistent copy of the base |
| [Troubleshooting](docs/en/troubleshooting.md) | Common situations and frequent questions |
| [Architecture](docs/en/architecture.md) | How the code is organised |

The reasoning behind each decision is in [`docs/design/`](docs/design/):
requirements, architecture decisions, source studies and the roadmap. Those
documents are in Portuguese.

## Known limits

Didi declares its own gaps, and the coverage commands (`didi coverage`,
`didi events coverage`) repeat them. The main ones:

- Cash distributions exist in structured form at the CVM only since October
  2022; before that, only through manual entry.
- Distributions of real-estate funds (FIIs), BDRs and ETFs have no automatic
  source: they come in through `didi events import-csv`.
- Splits, reverse splits and bonus issues have no structured source: they
  come from the price-jump detector and your confirmation.
- There is no fundamental data (earnings, payout, debt) and no sector
  classification.
- The import of statements from B3's "Área do Investidor" has not yet been
  validated against real files.

## Contributing

Contributions are welcome. Read [CONTRIBUTING.en.md](CONTRIBUTING.en.md),
which explains what fits in the project and what a pull request needs, and
the [code of conduct](CODE_OF_CONDUCT.md). Security issues follow
[SECURITY.md](SECURITY.md). Changes in each release are in
[CHANGELOG.en.md](CHANGELOG.en.md).

## License and notice

Distributed under the [MIT license](LICENSE).

Didi is a personal-use tool for querying public data. It is not investment
advice, does not replace a licensed professional and is not affiliated with
B3, the CVM or Banco Central. The data may be incomplete or wrong, and the
software comes with no warranty.
