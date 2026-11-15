# Contributing to Didi

**Language:** [Português](CONTRIBUTING.md) · English

Thank you for your interest. This document says what fits in the project, how
to set up your environment and what a pull request needs to be accepted.

## Before writing code

Didi has three product rules that decide what gets in. They are recorded as
architecture decisions and apply to every contribution:

1. **Facts and declared derivations, never judgement.** Didi does not
   recommend buying, selling or holding, does not score and does not rank by
   merit. A new feature must be a fact with provenance or a derived statistic
   that declares how it was computed. Read
   [ADR-0001](docs/design/adr/0001-recomendacoes.md) (in Portuguese),
   including rule 2-A on screening.
2. **Nothing is inferred silently.** Absence is not zero; a nominal price is
   not an adjusted one; proposed is not confirmed. When data is missing, the
   answer says so and why.
3. **Didi does not compute tax.** The portfolio exposes inputs, not the amount
   due. Read [ADR-0002](docs/design/adr/0002-carteira-custo-caixa-imposto.md)
   (in Portuguese).

For larger changes (a new data source, a new command, a schema change), open
an issue describing the problem before the pull request. Each phase built so
far was preceded by a short document in [`docs/design/`](docs/design/); the
same format works for new proposals. Those documents are in Portuguese;
proposals in English are welcome.

## Environment

You need Go at the version stated in [`go.mod`](go.mod). There is no CGO and
no other system dependency.

```sh
git clone https://github.com/phbpx/didi.git
cd didi
go build -o didi ./cmd/didi
go test ./...
```

The repository **contains no market data**, and the tests do not need any:
they use synthetic files produced by helper packages
(`internal/cotahist/cotahisttest`, `internal/proventos/proventostest`,
`internal/pdftext/pdftexttest`). To check the reader against a real file of
your own, without adding it to the repository:

```sh
DIDI_SAMPLE=~/Downloads/COTAHIST_D02032026.ZIP go test ./internal/cotahist -run RealSample -v
```

To experiment without touching your own base, use a separate data directory:

```sh
./didi --data /tmp/didi-dev status
```

## What a pull request needs

- **Tests.** New behaviour comes with a test; a bug fix comes with the test
  that used to fail. Tests describe visible behaviour, not implementation.
- **Clean formatting and analysis.** `gofmt -l .` prints nothing and
  `go vet ./...` passes. Continuous integration runs both, plus
  `go mod tidy` and `go test -race ./...`.
- **Documentation in both languages.** Whatever changes for users must show
  up in [`docs/pt/`](docs/pt/) and in [`docs/en/`](docs/en/). If you write
  only one of the languages, say so in the pull request and someone will
  complete the other.
- **No data.** No B3 files, CVM PDFs, SQLite databases or portfolio data, not
  even in tests. `.gitignore` already blocks the common cases.
- **A schema change** comes with a migration from the previous version
  (`internal/store`) and a test that opens an older base.
- **All four ports together.** The CLI, MCP, HTTP and `pkg/didi` expose the
  same core with the same contracts. A new query feature should reach all of
  them, or the pull request should say why not.
- **Signal names** describe the condition, never the action.
  `signals.CheckName` rejects the vocabulary of advice and the tests enforce
  it.

## Style

- Idiomatic Go, no new dependencies without need. The project leans on the
  standard library.
- Comments explain why, and where a rule comes from, citing the decision
  document when there is one.
- Error messages and tool output are in English; documentation and design
  decisions are in Portuguese and English.
- Commit messages: a one-line summary in the imperative, and in the body what
  changed and why.

## Reporting problems

Use the issue templates. Include the output of `didi version` and the
commands that reproduce the problem. **Do not paste your portfolio data.**
For security issues, follow [SECURITY.md](SECURITY.md) instead of opening a
public issue.

## License

By contributing, you agree that your contribution is distributed under the
project's [MIT license](LICENSE).
