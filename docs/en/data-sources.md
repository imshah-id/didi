# Data sources, limits and legal notice

**Language:** [Português](../pt/data-sources.md) · English

This page says where each piece of Didi's data comes from, how it reaches your machine, what each source does not cover and what your responsibilities are when you use them. It ends with the project's legal notice. Read it before trusting a number and before turning on any automatic download.

## The essentials

- **The repository and the binary contain no market data.** There are no quotes, distributions (proventos) or rates built in.
- All data is **fetched or imported by you**, to your machine, and stays in the local data directory (`~/.didi`, or `$DIDI_HOME`, or `--data DIR`).
- **You are responsible for complying with each source's terms of use.** Didi is a tool; access to the sources is made by you and in your name.
- **Didi is not affiliated with B3, the CVM (the Brazilian securities regulator) or the Banco Central do Brasil**, nor endorsed by them.
- Didi only accesses the network when you run a command that asks for it: `didi update --download`, `didi events update` and `didi rates update` (and `didi update` with `--events` or `--rates`). The queries, the MCP server and the HTTP API never fetch data from outside.

## Overview

| Source | What Didi uses | How it arrives | Command |
| --- | --- | --- | --- |
| B3, historical series (COTAHIST) | Daily quotes of the cash market (mercado à vista) | You download the file and import it; optional automatic download of the daily files only | `didi import`, `didi update` |
| CVM, Open Data Portal | IPE index and "Relatório de Proventos" PDFs: cash distributions of listed companies | Downloaded by the command | `didi events update` |
| Banco Central, SGS | The CDI (the Brazilian interbank deposit rate), SELIC and IPCA (the official consumer price index) series | Downloaded by the command | `didi rates update` |
| B3, Área do Investidor | Your "Negociação" (trading) and "Movimentação" (account activity) statements | You export and import them | `didi portfolio import --format b3` |
| You | Events and movements (movimentações) registered by hand or from CSV | Command line or file | `didi events add`, `didi events import-csv`, `didi portfolio add`, `didi portfolio import` |

Every imported file is identified by the SHA-256 of its content, recorded in the import history (`didi imports`) and copied to `~/.didi/originals`, so that each number in the base (the local database) points to the file it came from.

## B3: COTAHIST files

### What it is

B3 publishes the historical quote series in fixed-width text files called COTAHIST. There are three granularities:

| File | Content |
| --- | --- |
| Annual, `COTAHIST_A<year>.ZIP` (e.g. `COTAHIST_A2024.ZIP`) | A whole year |
| Monthly, `COTAHIST_M<month><year>.ZIP` (e.g. `COTAHIST_M032026.ZIP`) | One month |
| Daily, `COTAHIST_D<day><month><year>.ZIP` (e.g. `COTAHIST_D02032026.ZIP`) | One trading day (pregão) |

Didi reads the `.ZIP` directly (no need to extract it) or the `.TXT`.

### What Didi stores

From the file, Didi takes the quotes of the **cash market** (market type `TPMERC = 010`), of every BDI code (B3's code for the kind of instrument/lot): shares, units, real-estate funds (FIIs), ETFs, BDRs. The records of other markets (options, forwards, futures) are counted as "out of scope" and are not stored.

For each instrument and trading day, Didi keeps the open, high, low, average and close prices, the best bids and offers, quantity and volume, plus the identification fields of the file itself (ticker, ISIN, specification, BDI code, currency and quotation factor). The concepts are in [Concepts](concepts.md).

### How to import

```sh
# 1. download the file from B3's historical series page
# 2. import it
didi import ~/Downloads/COTAHIST_A2024.ZIP

# or leave the files in ~/.didi/incoming and run
didi update
```

The import is atomic (a failure midway leaves nothing in the base), the same file imported again is a `noop`, and an observation that arrives with a value different from the one already there becomes a recorded **conflict**: the existing data stays until you decide with `didi resolve`.

### Automatic download (optional)

```sh
didi update --download
```

By default Didi **downloads nothing from B3**. With `--download`, and only with it, the command fetches the **daily** files that are missing. The behavior, as it is in the code:

| Aspect | What happens |
| --- | --- |
| What is downloaded | Daily files only, from B3's public historical series address (`bvmf.bmfbovespa.com.br/InstDados/SerHist/`) |
| Which days | The business days after the last observation in the base, plus the business days with no observation at all in the 10 calendar days before it (to catch files published late) |
| Pace | One request at a time, with a 700 ms pause between them |
| Identification | `User-Agent` `didi/<version> (personal historical-quotes base)` |
| Limit per run | Refuses if the range exceeds 30 business days (`--max-days`) and suggests importing a monthly or annual file |
| Missing file | A holiday or a file not yet published shows up as "not available", not as an error |
| Repetition | A daily file already imported, or already present in `~/.didi/incoming`, is not downloaded again |
| Empty base | Does not download: import an annual file first, or pass `--from` |

B3's historical quotes page carries restrictions on automated collection. Didi's download was made for **personal use**, equivalent to a person downloading the day's files, and not for bulk collection. Even so, the decision and the responsibility are yours: read B3's terms of use and, **when in doubt, download the files manually** and use `didi import` or `didi update` without `--download`.

### File quirks already handled

The official layout is not always followed to the letter. What the reader already handles:

- **Trailer count (`TOTREG`).** In the annual files from 2025 onward the declared total counts only the quote records; in the earlier annual files and in the daily files it counts every line, including header and trailer. Both forms are accepted; any other rejects the file.
- **UTF-8 lines in a Latin-1 file.** A few isolated lines come with an accented character in UTF-8, which misaligns the columns. They are converted when they have exactly the 245 characters of the record.
- **Annual file of the current year.** The annual file of the year in progress exists and is updated by B3. Monthly and daily files of the same period, imported on top of it, become counted duplicates, with no effect.
- **A response that is not a file.** On download, the server sometimes answers with an HTML page instead of the file. Only a readable COTAHIST is accepted; the rest counts as "not available".
- **Records that collide inside the same file.** A file with two different lines for the same instrument and trading day is rejected whole: there is no way to know which one the source meant.

### Limits

- **Prices are nominal**: not adjusted for distributions, splits (desdobramentos) or inflation. The adjusted series (série ajustada) is a derived view, described in [Corporate events](events.md).
- **A ticker is not a permanent identity.** The same company can appear under different codes over time; Didi does not reconcile ticker changes.
- **A day with no row is not zero.** It means there is no observation of that instrument on that trading day in the base. Nothing is filled in.
- **The coverage is what you imported.** "Latest quote" is the latest one imported, not the latest one traded. `didi status` and `didi coverage` tell you what the base has.
- Each row has its own currency and its own quotation factor (`fatcot`: when it is 1000, the price is for a lot of a thousand units). Rows with different factors or currencies are not directly comparable.

## CVM: Open Data Portal

### What Didi uses

1. The **IPE index** (`ipe_cia_aberta_AAAA.zip`), the catalog of documents filed by listed companies. Didi uses only the rows of the "Relatório Proventos" category.
2. The **Relatório de Proventos PDFs** the index points to: the form in which the company declares each distribution, with ISIN, approval date, data-com (the last day on which a buyer still gets the right), payment date and gross value per share.

Each line of the form becomes a confirmed cash event, linked to its source document. The type (`dividendo` (dividend), `jcp` (interest on equity), `rendimento` (fund distribution)) is only assigned when the text of the document mentions exactly one of them; otherwise the event stays as `provento_dinheiro` (cash distribution of unspecified type).

### How it arrives

```sh
didi events update
```

The command downloads the indexes of the current and the previous year (or those of `--years`) and the PDFs not yet processed. The requests are sequential, with an 800 ms pause, identified by a `User-Agent` and with a new connection per request. When the server answers with something that is not a PDF, Didi tries again a few times; if it does not succeed, the document becomes `unavailable` and is tried again on the next run. With `--no-fetch`, nothing is downloaded.

The indexes are kept in `~/.didi/incoming/cvm` and the PDFs in `~/.didi/originals/cvm`.

### Limits

- **The distributions form (formulário de proventos) has only been structured since October 2022.** Earlier distributions have no source in Didi, unless you register them.
- **Splits, reverse splits (grupamentos) and bonus issues (bonificações) have no structured source.** They come from the price-jump detector (`didi events detect`) and only count after you confirm them.
- **FIIs, BDRs and ETFs have no automatic source of distributions.** They exist in the base only if you import them (`didi events import-csv`).
- **Not every PDF can be read.** Non-standard forms and empty files served by the CVM itself become `pending`, with the reason (`didi events pending`). Didi does not guess the content.
- **Companies refile forms.** Didi applies rules so as not to count the same distribution twice and leaves to you the cases the rule does not decide. See [Refilings and duplicates](events.md#refilings-and-duplicates).
- The values are the **gross** ones published; no tax is applied.
- The form also carries instruments that are not in your quote base (debentures, for example). Those events are stored and counted as "orphan ISIN".

## Banco Central: SGS

The Banco Central's Time Series Management System (Sistema Gerenciador de Séries Temporais, SGS) publishes series as open data. Didi uses three:

| Series | SGS code | Content | What for |
| --- | --- | --- | --- |
| `CDI` | 12 | Daily rate, in % per day | Fixed-income benchmark |
| `SELIC` | 11 | Daily rate, in % per day | Fixed-income benchmark |
| `IPCA` | 433 | Monthly change, in % | Real (deflated) return |

```sh
didi rates update                       # CDI and IPCA
didi rates update --series CDI,SELIC,IPCA
didi rates coverage                     # what the base has of each series
```

The first time, the command fetches each series from January 1, 2021; after that, only from a few days before the last stored point. The requests are sequential, with a 500 ms pause, and the original response is kept in `~/.didi/originals/bcb`. A value already stored is never overwritten: if the source brings a different value for the same date, that is counted as a conflict and the existing value stays.

Limits:

- A month's IPCA is only published in the following month. A real-return calculation whose window ends in a month not yet published is **clipped** to the last month available, and the response declares `clipped`.
- The daily CDI series can end one day before the quote base; the comparisons use only the common dates and say which.
- **Market indexes do not come from an index source.** Didi does not query the Ibovespa or any other index: it uses ETFs from your own base as an approximation (`BOVA11` for the Ibovespa, `SMAL11`, `IVVB11`, `DIVO11`), and declares that in the response. An ETF has a management fee and tracking error; it is not the index.

Details in [Indicators, benchmarks and real return](analytics.md).

## B3: Área do Investidor statements

The "Negociação" and "Movimentação" statements are exported **by you**, from your account, and imported with `didi portfolio import --format b3`. Didi does not connect to the Área do Investidor or to brokers.

The layouts of these two statements were implemented from the documentation and **have not yet been validated against real files**. An unknown column rejects the file instead of being interpreted by guesswork. See [Portfolio](portfolio.md#b3-área-do-investidor-statements).

## Known gaps

`didi events coverage` (and the `known_gaps` field in JSON responses) declares the gaps (lacunas) of the event base. The first three apply to any base; the last two only appear while the condition exists.

| Gap | Effect |
| --- | --- |
| Cash distributions have only been structured at the CVM since October 2022 | The earlier period (from January 2021) has no source in this base, unless you register the events |
| Splits, reverse splits and bonus issues have no structured source | They depend on the price detector and on manual confirmation |
| Distributions of FIIs, BDRs and ETFs have no automatic source | No events means "not imported", not "paid nothing". Only the ISINs of shares are checked against the CVM documents |
| N CVM documents could not be read (with the count by filing year) | The distributions declared only in them are missing: distributions and adjusted returns are **understated** around those dates |
| N corporate acts (atos societários) have a refiling (reapresentação) not yet settled | The same distribution may be counted twice: accumulated distributions and yields may be **overstated**. Settle them with `didi events dedup`, `events cancel` or `events distinct` |

Other limits that apply to the whole:

- The base covers only what you imported, over the period you imported.
- Only the cash market is stored.
- Ticker changes are not reconciled.
- The portfolio (carteira) results carry declared assumptions (implicit deposits, estimated distributions, missing fees, stale quotes). See [Portfolio](portfolio.md#declared-assumptions-you-need-to-read).

## Legal notice

**Didi provides facts and derived statistics, for personal use.** Quotes, events and rates are facts with a recorded origin; returns, volatility, signals and portfolio results are statistics computed from them, with the method and the assumptions declared in the response.

**Didi does not recommend buying, selling or holding any asset.** Nothing it returns is a buy or sell signal. The signals and the screening (triagem) describe factual, dated conditions, and the criteria of a screening are always the ones you chose; there are no ready-made lists and no scores. The decision and the judgment belong to whoever uses it. The reasons are in [ADR-0001](../design/adr/0001-recomendacoes.md) (in Portuguese).

**It is not investment advice** and does not replace a licensed professional. In Brazil, recommending investments to third parties is an activity regulated by the CVM; if you use Didi's data to advise other people, those rules apply to you.

**Didi does not compute tax.** The portfolio exposes inputs (sales by month and class, realized result, the portfolio's average cost), not the amount due. It does not know your trades at other brokers, exemptions, the offsetting of losses or the day-trade rules. The reasons are in [ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md).

**The data may be incomplete or wrong.** The sources have gaps and errors, the file readers can fail, and the base only has what you imported. Check whatever matters against the original source.

**There is no warranty of any kind.** The software is distributed under the [MIT license](../../LICENSE), "as is", without warranties and without liability of the authors for losses arising from its use.

## See also

- [Corporate events and adjusted series](events.md)
- [Portfolio](portfolio.md)
- [Concepts](concepts.md)
- [Troubleshooting](troubleshooting.md)
- [Project PRD](../design/PRD.md) (in Portuguese)
