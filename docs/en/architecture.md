# Architecture

**Language:** [Português](../pt/architecture.md) · English

This page describes how Didi is built: the design principles, the packages of the Go module, the data directory, the SQLite database and the path a piece of data travels from the file to a response. It is for anyone who wants to contribute to the code and for anyone who wants to understand why Didi behaves the way it does.

## Design principles

Didi separates three things and never mixes them.

| Layer | What it is | Where it lives | Examples |
| --- | --- | --- | --- |
| **Facts with provenance** | What a source published or what you recorded, with the origin kept | Stored in the database | A quote (points to the import and the line of the file), a CVM event (points to the document; the CVM is the Brazilian securities regulator), a portfolio movement (movimentação) |
| **Declared derivations** | Everything computed from the facts | Computed on every query, never stored | Adjusted series (série ajustada), indicators, signals, screening (triagem), position, average cost, performance |
| **Judgment** | Whether something is good, expensive, cheap, whether it is time to buy | **Outside Didi** | It stays with the person or the system that consumes the data |

From this come the rules you find throughout the code:

- **Nothing is inferred silently.** When Didi assumes something (an implicit deposit, an estimated distribution (provento), an ex date derived from the calendar), the response says so. When it cannot compute, it gives the reason instead of filling in. The caveats travel with the results: several packages export a `Notes` variable that goes with each response.
- **The raw series (série bruta) never changes.** Adjusted prices are not stored. A quote is only replaced by your explicit decision on a conflict.
- **Source facts are not edited.** A correction creates a new record and cancels the previous one, with a pointer between the two, a reason and an audit trail. This holds for events and for movements.
- **Only what is confirmed enters the calculations.** A detector proposal does not change any series until a person confirms it.
- **Revision counter.** An integer, incremented in every transaction that changes data. Every response states the revision it was computed at, and the pagination cursors are tied to it: if the base (the local database) changes between two pages, the cursor is refused instead of stitching different states together.
- **No recommendation and no tax.** Didi exposes facts and statistics; it does not recommend trades ([ADR-0001](../design/adr/0001-recomendacoes.md), in Portuguese) and does not compute tax ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md)).
- **Exact values.** Money is an integer in cents, distribution values and rates are fixed-scale integers, dates are ISO text. Floating point only appears in the derived statistics, which are not stored.

## Overview

```text
   files and sources                  core                            ports
 ┌────────────────────┐
 │ COTAHIST (B3)      │──┐
 │ IPE index and PDFs │  │   ┌──────────────────────────┐
 │   (CVM)            │──┼──▶│ ingestion                │
 │ SGS series (BCB)   │  │   │ ingest · events ·        │
 │ CSV and statements │──┘   │ benchmarks · portfolio   │
 │   (you)            │      └────────────┬─────────────┘
 └────────────────────┘                   │ atomic transaction,
                                          │ SHA-256, revision
                                          ▼
                             ┌──────────────────────────┐
                             │ store: SQLite (didi.db)  │
                             │ facts + provenance       │
                             │ + originals/             │
                             └────────────┬─────────────┘
                                          │ read
                                          ▼
                             ┌──────────────────────────┐      ┌─ CLI   (didi ...)
                             │ queries and derivations  │      ├─ MCP   (didi mcp)
                             │ query · events (adjust) ·│─────▶├─ HTTP  (didi serve)
                             │ analytics · signals ·    │      └─ Go    (pkg/didi)
                             │ screen · benchmarks ·    │
                             │ portfolio                │   same types, same
                             └──────────────────────────┘   contracts, same notes
```

## Module layout

The module is `github.com/phbpx/didi`, in Go, without CGO (the SQLite driver is `modernc.org/sqlite`, in pure Go).

| Package | Role |
| --- | --- |
| `cmd/didi` | The executable; it only calls `internal/cli` |
| `pkg/didi` | Importable facade: a client over a local data directory, with the same operations and types as the other ports. The market base is read-only; the portfolio is read and write |
| `internal/store` | Owner of the SQLite database: opening, schema migration, revision, backup |
| `internal/types/civil` | Calendar date with no time or time zone (the date of a trading day) |
| `internal/types/dec` | Exact decimals: money as integer cents |
| `internal/cotahist` | Reader of the fixed-width COTAHIST files (TXT or ZIP) |
| `internal/ingest` | Import of the COTAHIST files into the database: atomic, idempotent, with explicit conflicts and provenance |
| `internal/updater` | Update: imports whatever is new in `incoming` and, if asked, downloads the daily files that are missing |
| `internal/b3source` | Download of the COTAHIST files from B3 (optional, sequential, with a pause) |
| `internal/cvmsource` | Download of the IPE index and of the CVM documents |
| `internal/bcbsource` | Download of the Banco Central's SGS series |
| `internal/cvmindex` | Reader of the IPE index (no network) |
| `internal/pdftext` | Extraction of positioned words from system-generated PDFs |
| `internal/proventos` | Reader of the CVM's "Relatório de Proventos" over the positioned words; failures become declared problems, not guesses |
| `internal/events` | Event core: documents, events, jump detector, manual confirmation, refiling (reapresentação) rule and computation of the adjusted series |
| `internal/query` | Read side: the single interpretation of the data that every port uses (instruments, history, latest quote, coverage, imports) |
| `internal/indicators` | Pure statistics over a daily series (return, CAGR, volatility, drawdown, averages); no database and no network |
| `internal/analytics` | Joins the series (raw or adjusted) with `indicators`: a single answer to "how much did it return" on every port |
| `internal/benchmarks` | Reference series (CDI, the Brazilian interbank deposit rate; SELIC; IPCA, the official consumer price index), comparison with a benchmark and real return |
| `internal/signals` | Factual, dated conditions of an instrument; no judgment and no aggregation |
| `internal/screen` | Screening: which instruments satisfy the criteria given by whoever asks; no built-in criteria |
| `internal/portfolio` | Portfolio core: the ledger of movements and everything derived from it |
| `internal/xlsx` | Minimal reader of `.xlsx` spreadsheets, using only the standard library |
| `internal/csvout` | CSV output, the same for the CLI and for the HTTP API, in the `en` and `br` dialects |
| `internal/cli` | The command line: administration and queries |
| `internal/mcpserver` | MCP server: a thin adapter over the cores, with the caveats repeated in the description of each tool |
| `internal/httpapi` | Local JSON API, read-only |

Test support packages: `internal/cotahist/cotahisttest`, `internal/pdftext/pdftexttest` and `internal/proventos/proventostest`.

Only three packages access the network (`b3source`, `cvmsource`, `bcbsource`), and only when an update command calls them.

## Data directory

Everything lives in one directory: `~/.didi` by default, or the value of `$DIDI_HOME`, or that of `--data DIR`.

```text
~/.didi/
├── didi.db              SQLite database (in WAL mode there are also didi.db-wal and didi.db-shm)
├── originals/           a copy of each imported file (the COTAHIST files live here)
│   ├── cvm/             IPE indexes and Relatório de Proventos PDFs
│   ├── bcb/             responses from the Banco Central's SGS
│   ├── manual/          imported event CSVs
│   └── portfolio/       portfolio CSVs and statements
└── incoming/            where you leave the COTAHIST files for `didi update`
    └── cvm/             downloaded IPE indexes
```

The directory is self-contained: copying the folder is copying the base. For a consistent copy while Didi is in use, see [Backup](backup.md).

## Database

A single SQLite file, opened with `journal_mode = WAL`, `synchronous = NORMAL`, foreign keys on and a `busy_timeout` of 5 seconds. The schema is at **version 5**; migration is automatic on open, one step per version, each in its own transaction. A database of a version newer than the binary is refused.

The schema is the contract: the packages write their own SQL against it, with no repository layer.

| Table | Since | What it stores |
| --- | --- | --- |
| `meta` | v1 | Key-value pairs: `schema_version` and `revision` |
| `imports` | v1 | One row per import attempt, successful or not: type (`kind`), name, SHA-256, size, timestamps, status, counts, revision. It covers COTAHIST, CVM indexes, Banco Central series, event CSVs and portfolio files |
| `instruments` | v1 | The identity an observation belongs to: ticker, market type, term and BDI code (B3's code for the kind of instrument/lot), with the most recent descriptive fields |
| `observations` | v1 | One row per instrument and trading day: prices, quantity, volume, ISIN, currency, quotation factor, and the source import and line |
| `conflicts` | v1 | The same observation with different values in distinct imports; the existing data stays until resolution |
| `event_documents` | v2 | One source document per (source, protocol, version): index metadata, link, SHA-256, file path, status and note |
| `events` | v2 | Corporate events by ISIN: type, dates, value or factor, status, source, document and line, `supersedes_id` and `superseded_by` pointers, reason, revision |
| `event_changes` | v2 | Audit trail of the events: action, before, after, reason, revision |
| `reference_series` | v3 | Points of the reference series (CDI, SELIC, IPCA), in fixed scale; never overwritten |
| `portfolios` | v4 | Named portfolios |
| `movements` | v4 | Recorded movements: type, date, ISIN and ticker, quantity, price, fees, value, event, account, note, source, import and line, status, reason, revision |
| `movement_changes` | v4 | Audit trail of the movements |
| `asset_classes` | v5 | Asset classes you pinned for an ISIN |

Notice what has **no** table: adjusted prices, indicators, signals, positions, cash, performance. The only "interpreted" information that is stored is the asset class pinned by hand, because it is a fact you declared, not a computed value.

## Four ports over one core

| Port | Package | For whom | Writes? |
| --- | --- | --- | --- |
| CLI (`didi ...`) | `internal/cli` | You, in the terminal; scripts | Yes: it is the administration port (imports, events, portfolio) |
| MCP (`didi mcp`) | `internal/mcpserver` | Assistants, over stdio | No |
| HTTP (`didi serve`) | `internal/httpapi` | Another process or language, on `127.0.0.1` | No |
| Go (`pkg/didi`) | `pkg/didi` | A Go program in the same process | Only in the portfolio |

The ports are thin adapters. None has business rules of its own: they all call the same services (`query`, `events`, `analytics`, `signals`, `screen`, `benchmarks`, `portfolio`) and return the same structures, serialized as JSON with the same field names. That is why:

- `didi --json indicators PETR4`, the MCP tool `get_indicators`, `GET /v1/indicators` and `Client.Indicators` return the same object;
- the notes (`notes`), the warnings (`warnings`) and the revision (`revision`) go with the response on any port; the HTTP API repeats the revision in the `X-Didi-Revision` header;
- the CLI's CSV and the HTTP API's CSV come out of the same package (`internal/csvout`);
- the portfolio can be hidden from MCP and from HTTP with `--no-portfolio`.

References: [CLI](cli.md), [MCP](mcp.md), [HTTP API](http-api.md), [Go package](go-package.md).

## How an import flows

```text
COTAHIST file ─▶ cotahist (reader) ─▶ ingest (classifies) ─▶ store (one transaction)
```

1. **Identification.** The file is read and its SHA-256 is computed. If the same content has already been imported successfully, the attempt is recorded as `noop` and nothing else happens.
2. **Reading.** `internal/cotahist` opens the TXT or the ZIP, validates header and trailer and hands over the quote records one by one.
3. **Scope.** Only the cash market (mercado à vista) is stored; the rest is counted as out of scope.
4. **Classification.** Each record is compared with what the base already has: equal is a **duplicate** (counted), different is a **conflict** (recorded, the existing one stays), new is **accepted** with a pointer to the import and the line.
5. **Check.** The sum of accepted, duplicates, conflicts and out of scope must match the file's total number of records. A file whose own records collide is rejected whole.
6. **Writing.** Everything happens in **one transaction**: if something fails, nothing becomes visible. If any data changed, the revision is incremented in the same transaction.
7. **Preservation.** The original file is copied to `originals/`.

The other imports (CVM index, event CSV, Banco Central series, portfolio files) follow the same mold: SHA-256 for idempotency, one row in `imports`, one transaction, a copy of the original.

## How events flow

```text
IPE index ─▶ listed documents ─▶ PDF ─▶ pdftext ─▶ proventos ─▶ events ─▶ refiling
(cvmindex)   (event_documents)          (words)    (lines)      (confirmado) rule
```

1. **Index.** `cvmindex` reads the IPE index; the rows of the "Relatório Proventos" category become documents with status `listed`.
2. **Document.** Each listed document is downloaded (or read from disk) and kept in `originals/cvm`.
3. **Reader.** `pdftext` extracts the words with their coordinates; `proventos` anchors itself on the form's labels and reads the cells by column. If something does not add up, the document becomes `pending` with the problems listed. There is no "approximate" reading.
4. **Events.** Each line of the form becomes a `confirmado` (confirmed) event, with source `cvm_ipe`, linked to the document and the line.
5. **Refiling.** In the same transaction: a line identical to one in another document creates no event; a newer version of the same protocol (filing number) cancels the events of the previous one; and the refiling rule across protocols replaces, line by line, the lower version with the higher one. What the rule does not decide is left to a person. Details in [Corporate events](events.md#refilings-and-duplicates).

In parallel, the price-jump detector creates `proposto` (proposed) events, and the manual commands create, confirm, replace or cancel events. Every change of state goes to `event_changes`.

## How the derived views are computed

None of them is stored. Each query recomputes from the facts:

| View | How it is computed |
| --- | --- |
| Adjusted series | `events` reads the instrument's whole raw series and the `confirmado` events of its ISINs and applies multiplicative factors working backward; only then does it cut out the requested window. Stretches that cannot be adjusted come out marked |
| Indicators | `analytics` picks the series (adjusted or raw) and hands the closes to `indicators`, which is pure |
| Signals | `signals` combines the raw series, the adjusted one and the events into named, dated conditions, each with the source and the window used |
| Screening | `screen` computes the signals of the declared universe and filters by the criteria of whoever asked, counting what could not be evaluated |
| Comparisons and real return | `benchmarks` aligns the instrument's series with a reference series or with an ETF from the base on the common dates |
| Portfolio | `portfolio` reprocesses the whole ledger of movements, applying the confirmed events on the right dates, and from that derives position, cash, distributions and performance |

**Why nothing derived is stored:**

- **A single source of truth.** If the adjusted price were stored, there would be two numbers for the same day and the doubt about which one is up to date.
- **Facts change.** An event confirmed, corrected or canceled today changes the adjusted series of the whole past. Recomputing is always right; cache invalidation is where the bugs live.
- **Audit.** A response declares the revision and the events used. With the same revision, the same question gives the same answer.
- **The cost is worth it.** The base is local; recomputing costs little next to the risk of serving a stale number.

## Tests

```sh
go test ./...
```

- **There is no real data in the repository.** The tests build their own files:
  - `internal/cotahist/cotahisttest` generates synthetic COTAHIST files;
  - `internal/pdftext/pdftexttest` generates small, real PDFs from positioned words, with the same structure as the CVM forms;
  - `internal/proventos/proventostest` assembles the layout of the distributions form (Formulário de Proventos), so that the reader is tested end to end (bytes, words, records) without any CVM document.
- The database tests use an in-memory SQLite (`store.Open(":memory:")`).
- An optional test of the COTAHIST reader runs against a real file that you supply yourself, pointed to by the `DIDI_SAMPLE` variable; without it, the test is skipped:

```sh
DIDI_SAMPLE=~/Downloads/COTAHIST_D02032026.ZIP go test ./internal/cotahist -run RealSample -v
```

## Going deeper

The design history lives in `docs/design/` (in Portuguese):

| Document | Subject |
| --- | --- |
| [PRD](../design/PRD.md) (in Portuguese) | The quote base, the import guarantees, the MCP |
| [PRD-F6](../design/PRD-F6-EVENTOS.md) | Corporate events and adjusted series; §6 and §14 carry the refiling rules |
| [PRD-F7](../design/PRD-F7-INTEGRACAO.md) | Indicators, HTTP API and Go package |
| [PRD-F8](../design/PRD-F8-SINAIS.md) | Signals |
| [PRD-F9](../design/PRD-F9-BENCHMARK.md) | Benchmarks and real return |
| [PRD-F11](../design/PRD-F11-CARTEIRA.md) | Portfolio |
| [PRD-F12](../design/PRD-F12-TRIAGEM.md) | Screening by signals |
| [ADR-0001](../design/adr/0001-recomendacoes.md) | Why Didi does not recommend |
| [ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md) | Portfolio: average cost, implicit cash, tax left out |
| [Roadmap](../design/ROADMAP.md) | Phases delivered and upcoming |

These documents record the decisions at the time they were made. When they diverge from the code, the code wins.

## See also

- [Concepts](concepts.md)
- [Data sources, limits and legal notice](data-sources.md)
- [Corporate events and adjusted series](events.md)
- [Portfolio](portfolio.md)
- [Go package](go-package.md)
