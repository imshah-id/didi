# Didi documentation

**Language:** [Português](../pt/README.md) · English

These guides cover Didi from start to finish. If this is your first time,
follow the order of the first section; the rest is for reference.

A note on vocabulary: Didi deals with the Brazilian market, and some terms
have no exact English equivalent. The guides keep the Portuguese term where
the tool itself uses it (`data-com`, JCP, `provento`, BDI) and explain it on
first use.

## Start here

1. [Getting started](getting-started.md): install, import the first file and
   run the first queries.
2. [Concepts and semantics](concepts.md): what the numbers Didi returns mean,
   and what it refuses to infer.
3. [Data sources, limits and legal notice](data-sources.md): where each piece
   of data comes from, what is missing and your responsibilities.

## Guides by subject

- [Corporate events and adjusted series](events.md): distributions, splits,
  the adjusted series, duplicates and manual review.
- [Indicators, benchmarks and real return](analytics.md): return, risk,
  comparison with CDI and ETFs, deflation by the IPCA.
- [Signals and screening](signals-and-screening.md): factual conditions of an
  instrument and the search for instruments by your own criteria.
- [Portfolio](portfolio.md): movements, positions, income and performance.
- [Backup and restore](backup.md).

## Ports

- [MCP server for assistants](mcp.md): setup and tool reference.
- [Command-line reference](cli.md): every command and option.
- [HTTP API](http-api.md): routes, parameters and errors.
- [Go package](go-package.md): the core inside your own program.

## When something goes wrong

- [Troubleshooting and frequent questions](troubleshooting.md).

## To understand or contribute

- [Architecture](architecture.md): principles, packages, database schema.
- [Contributing](../../CONTRIBUTING.en.md).
- [Design history](../design/README.md): requirements, architecture
  decisions, source studies and roadmap (in Portuguese).
