# Changelog

**Language:** [Português](CHANGELOG.md) · English

Changes in each release, newest first. The project follows
[semantic versioning](https://semver.org/); while the version is 0.x, a minor
release may change contracts. The reasoning behind each phase is in
[`docs/design/ROADMAP.md`](docs/design/ROADMAP.md) (in Portuguese).

## Unreleased

- Complete public documentation in Portuguese and English (`docs/pt`,
  `docs/en`).
- MIT license, contributing guide, code of conduct, security policy and
  continuous integration.
- Design documents (PRDs, ADRs, roadmap) moved to `docs/design/`.
- `didi version` shows the module version when installed with `go install`.
- Fix: `didi backup` now also copies the original files kept in
  subdirectories (CVM documents, Banco Central series, manual CSVs,
  statements).
- Share-event detector (phase 13, first part): it runs on its own after
  `import`, after `update` (`--no-detect` turns it off) and after every
  command that changes events; each proposal gets an evidence
  (`corroborated`, `typical_ratio`, `level_held`, `price_move`,
  `market_wide`, `cash_explained`...), shown by `events list` and
  `get_corporate_events`; a rejected jump does not come back; the default
  tolerance is 4% (the CLI used 2%); it no longer waits 20 sessions after
  the jump. Nothing is applied without confirmation.
- Help corrected: `update --events` fetches from the CVM only together with
  `--download`; `update --rates` updates CDI and IPCA; `rates -h` and
  `events replace -h` show usage; the `GET /v1` index lists every portfolio
  route.

## 0.15.x — 2026-11-15

Screening by signals and a clean-up of corporate events.

- **Screening** (`didi screen`, MCP tool `screen_signals`, `GET /v1/screen`,
  `Client.Screen`): instruments whose signals satisfy the caller's criteria.
  One signal per comparison, joined by AND, ordered by at most one signal,
  with a declared universe and a count of what could not be evaluated. No
  built-in criteria (ADR-0001, rule 2-A).
- New signals: `median_volume_21d` and `distributions_count_12m`.
- `didi events dedup --dry-run`; an exact duplicate now requires different
  documents, and equal installments of one document that had been cancelled
  by mistake are restored.
- `didi events distinct`: records that two events are distinct distributions,
  for the pairs the refiling rule does not decide.
- The events coverage declares open refilings (`unsettled_refiled_acts`),
  reviewed pairs and unread documents.
- Reader for the first format of the CVM distributions form (payment dates in
  US order until 3 November 2022, empty date, blank company name).
- The gap for distributions of FIIs, BDRs and ETFs now points to the manual
  CSV import instead of saying "out of scope".

## 0.14.0 — 2026-11-09

- Refiling rule across protocols: the same act filed again under a higher
  form version replaces the earlier line, matched by the closest value within
  10%.

## 0.13.0 — 2026-11-09

- Portfolio: import of the B3 "Movimentação" statement, reconciled against
  the events of the base, with fraction auctions and estimates replaced by
  received distributions.

## 0.12.0 — 2026-11-09

- Portfolio: import of the B3 "Negociação" statement (`--format b3`), asset
  classes and sales by month and class.

## 0.11.0 — 2026-11-08

- Portfolio: performance (TWR, MWR, benchmark, real return), estimated and
  recorded income, and the MCP, HTTP and Go ports.

## 0.10.0 — 2026-11-08

- Portfolio: ledger of movements, positions, average cost and implicit cash.

## 0.9.0 — 2026-11-08

- `didi events import-csv`: manual events from a CSV file, for what the
  sources lack (FII distributions, distributions before October 2022).

## 0.8.0 — 2026-11-08

- CSV export in the CLI (`--csv`, `--locale`) and the HTTP API
  (`format=csv`).

## 0.7.0 — 2026-11-08

- Real return, deflated by the IPCA (`didi real`, `get_real_return`).

## 0.6.0 — 2026-11-08

- Benchmarks: CDI and SELIC from Banco Central and market indexes through
  ETFs of the base itself (`didi compare`, `didi rates`).

## 0.5.0 — 2026-11-08

- Descriptive signals (`didi signals`, `get_signals`): dated factual
  conditions, without the vocabulary of advice.

## 0.4.0 — 2026-11-08

- Indicators (return, CAGR, volatility, drawdown, moving averages), a local
  HTTP API and the Go package `pkg/didi`.

## Before 0.4.0 — 2026-11-08

- Corporate events from the CVM and the adjusted series.
- Incremental update, `status` and paged search.
- COTAHIST quote base with atomic and idempotent loading, explicit conflicts,
  provenance and a read-only MCP server.
