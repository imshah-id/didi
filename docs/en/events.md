# Corporate events and adjusted series

**Language:** [Português](../pt/events.md) · English

This page explains how Didi stores distributions (proventos), splits (desdobramentos), reverse splits (grupamentos) and bonus issues (bonificações), where they come from, how you check and correct them, and how they become the adjusted series (série ajustada). It is for anyone who wants to compare prices over time without being fooled by a split or a dividend, and for anyone who needs to understand why a yield or a return came out the way it did.

## What events are and why they matter

The quote series you import from B3 is **nominal**: the price of each trading day (pregão), as it was traded. Two kinds of event make that price change without the value of the investment changing.

| Group | Types in Didi | What happens |
| --- | --- | --- |
| Cash distribution | `dividendo` (dividend), `jcp` (interest on equity), `rendimento` (fund distribution), `provento_dinheiro` (cash distribution of unspecified type) | The company pays an amount per share; on the first trading day without the right (ex date) the price tends to open lower |
| Event on the number of shares | `desdobramento` (split), `grupamento` (reverse split), `bonificacao` (bonus issue) | The number of shares changes and the price changes in inverse proportion |

A few terms that appear throughout the page:

- **Data-com** (`com_date`): data-com (the last day on which a buyer still gets the right), that is, the last day on which whoever holds the instrument is entitled to the distribution.
- **Ex date** (`ex_date`): the first trading day without the right. When the source does not state it, Didi uses the first trading day in the base (the local database) after the data-com and marks `ex_date_derived`.
- **JCP**: interest on equity (juros sobre capital próprio), a cash distribution with tax withheld at source.
- **ISIN**: the instrument's international code (`BRPETRACNPR6`). Events are stored by ISIN, not by ticker, because the ticker can change.
- **`provento_dinheiro`**: a cash distribution whose type the source did not make clear. Didi only uses `dividendo`, `jcp` or `rendimento` when the text of the document mentions exactly one of them; when in doubt, the generic type stays.

Values are always **gross per unit**, with eleven decimal places, as in the form of the CVM (the Brazilian securities regulator). No tax is applied.

## Sources and their limits

| What | Source | Limit |
| --- | --- | --- |
| Cash distributions of listed companies | CVM Open Data Portal: the IPE index (document catalog) and the "Relatório de Proventos" PDFs | The form has only been structured since **October 2022**. Before that, only what you register |
| Split, reverse split, bonus issue | No structured source | They come from the price-jump detector, and only count after you confirm them |
| Distributions of real-estate funds (FIIs), BDRs and ETFs | No automatic source | They exist in the base only if you import them (`didi events import-csv`). With no events, read "not imported", never "paid nothing" |

In addition, some CVM PDFs cannot be read (a non-standard form, an empty file served by the CVM itself). They stay **pending**, with the reason, and the distributions declared only in them are missing from the base. The `didi events coverage` command tells you how many there are. More details in [Data sources](data-sources.md).

## Life cycle of an event

Each event has a status:

| Status | Meaning | Enters the adjusted series and the portfolio? |
| --- | --- | --- |
| `proposto` (proposed) | Suggested by the jump detector; nobody has checked it yet | No |
| `confirmado` (confirmed) | It came from a CVM document, or a person confirmed or registered it | **Yes** |
| `rejeitado` (rejected) | A proposal discarded by a person | No |
| `cancelado` (canceled) | Replaced by a refiling (reapresentação) or by a manual correction, or canceled by a person | No |

And a source (`source`): `cvm_ipe` (read from a CVM PDF), `detector` (a detector proposal) or `manual` (registered, imported from CSV or confirmed by you).

Only `confirmado` events enter any calculation.

## Workflow

### 1. Fetch the CVM events

```sh
didi events update
```

The command downloads the IPE index for the current and the previous year, records the "Relatório de Proventos" documents listed, downloads the new PDFs, reads each one and creates the events as `confirmado`. The requests are sequential, with a pause between them.

| Flag | Effect |
| --- | --- |
| `--years 2025,2026` | Years of the indexes (default: current and previous year) |
| `--no-fetch` | Downloads nothing; uses only the indexes and PDFs already on disk |
| `--limit N` | Processes at most N documents in this run (0 = all) |
| `--retry-pending` | Tries again to read the documents that stayed pending (useful after updating Didi) |

The indexes are kept in `~/.didi/incoming/cvm` and the PDFs in `~/.didi/originals/cvm`.

Illustrative output:

```text
completed ipe_cia_aberta_2026.zip: 61234 rows, 1520 proventos documents, 14 new, 1506 unchanged, 0 superseded
documents: considered 14 · fetched 14 · imported 13 · pending 1 · unavailable 0 · skipped 0
events: created 19 · cancelled (reapresentação) 2 · replaced by a refiling of the same act 1 · repeated lines 4 · orphan ISIN 0 · ex dates filled 3 · base revision 412
see: didi events pending
```

"Orphan ISIN" counts events of instruments that have no quotes in your base (debentures, for example). "Ex dates filled" are ex dates that could be derived because the base already has the trading day after the data-com.

`didi update --events` runs the same update after importing quotes, for the indexes of the current and the previous year. Note: in that command the CVM download only happens together with `--download`; without it, only what is already on disk is processed.

### 2. Query

```sh
didi events list PETR4
didi events list BRPETRACNPR6 --from 2025-01-01 --type jcp,dividendo
didi events list PETR4 --all
```

The argument is a ticker or an ISIN. Without `--status` or `--all`, the list brings `confirmado` and `proposto`.

| Flag | Effect |
| --- | --- |
| `--from`, `--to` | Data-com range (`YYYY-MM-DD`) |
| `--type` | Types, comma-separated |
| `--status` | Statuses, comma-separated |
| `--all` | Includes `rejeitado` and `cancelado` |
| `--limit` | Maximum number of rows (default 200) |
| `--after ID` | Continues after this id (the output tells you with `more: --after N`) |

Illustrative output:

```text
ID    ISIN          TYPE       STATUS      COM         EX           PAYMENT     VALUE          FACTOR  SOURCE   DOC   NOTE
1203  BRXXXXACNPR1  dividendo  confirmado  2025-04-16  2025-04-17*  2025-05-20  0.35000000000          cvm_ipe  877
1388  BRXXXXACNPR1  jcp        confirmado  2025-08-21  2025-08-22*  2025-09-22  0.12000000000          cvm_ipe  912
2 events · revision 412 · ex* = derived from the base calendar
```

With `--json` you get every field, including `supersedes_id`, `superseded_by`, `detail` and `reason`. With `--csv`, the same list as CSV.

### 3. See what was not read

```sh
didi events pending            # pending and unavailable documents, with the reason
didi events docs --status imported --limit 20
```

`docs` lists the source documents. The statuses are `listed` (in the index, not yet processed), `imported`, `pending` (the reader did not understand it; the NOTE column says why), `superseded` (there is a newer version of the same protocol, that is, the same filing number) and `unavailable` (the CVM did not return a PDF). `pending` is the same as `docs --pending`.

Didi never guesses a document it did not understand. If the distribution matters to you, register it by hand (`add` or `import-csv`, below).

### 4. Detect events on shares

```sh
didi events detect MGLU3
didi events detect                      # every instrument in the cash market
```

The detector walks the series looking for jumps between one day's close and the next day's open. When the jump is close to a typical ratio (1:2, 10:1, +10%...), the proposal already comes with a type and a factor; otherwise it comes with the label `livre` (free) and no factor. A change in the quotation factor (`fatcot`) is not treated as an event.

| Flag | Effect |
| --- | --- |
| `--threshold` | Minimum relative jump between a close and the next open (default 0.25) |
| `--tolerance` | Maximum relative distance to a typical ratio (default 0.04) |
| `--min-obs` | Observations required before the jump (default 20); none after it |
| `--bdi` | Filters by BDI code (B3's code for the kind of instrument/lot) |

Each jump becomes a `proposto` event. Running it again does not duplicate proposals, and a jump you rejected does not come back: the NEW column shows what is new. A proposal is a hypothesis; a price jump can have other causes, and nothing is applied to the adjusted series or to the portfolio before you confirm it.

You do not have to remember to run the detector: the same pass runs on its own after `didi import`, after `didi update` and after every command that changes events (`--no-detect` turns it off for the loads). On every pass the open detector proposals are reclassified and get an **evidence**, which says what the prices, the volume and the other events around the jump show. The evidence describes the data; it is neither a score nor a verdict.

| Evidence (`evidence`) | What the data show |
| --- | --- |
| `corroborated` | Integer ratio (1:n or n:1), the price stayed at the new level and the money volume stayed about the same, as in a split or a reverse split |
| `corroborated_by_sibling` | Integer ratio and level held, and another class of the same company has the same ratio on the same date, corroborated on its own or already confirmed |
| `typical_ratio` | Typical ratio and level held, without the corroboration above (includes bonus-issue ratios and recent jumps) |
| `level_held` | No typical ratio, but the price stayed at the new level |
| `price_move` | The price did not stay at the new level |
| `market_wide` | Ten or more companies jumped the same way on the same day: that is the market, not one company's event |
| `cash_explained` | A confirmed cash distribution with the same ex date explains the drop |

The evidence shows in `didi events list` and in `get_corporate_events`, with the numbers behind it. It can be wrong: a spin-off passes the same tests as a split, and a market fall can keep the volume in range. That is why the rule stands that only your confirmation applies an event.

### 5. Confirm or reject a proposal

```sh
didi events confirm 2675 --reason "EGM of 2024-05-24 approved a 10:1 reverse split" --factor 1/10
didi events reject 2680 --reason "price drop, there was no event"
```

`--factor N/D` means: new quantity = old quantity × N / D. A reverse split of ten shares into one is `1/10`; a split of one into two is `2/1`; a 10% bonus issue is `110/100`.

`confirm` also accepts `--type`, `--ex-date` and `--com-date` to correct what the detector proposed. An event on shares can only be confirmed with a factor. The confirmed event's source becomes `manual`, because a person answered for it; the detector's evidence is kept.

### 6. Register an event by hand

```sh
didi events add --isin BRPETRACNPR6 --type dividendo --com 2021-06-28 --value 0.5 --payment 2021-07-15 --reason "notice to shareholders of 2021-06-15"
```

| Flag | Effect |
| --- | --- |
| `--isin` | The instrument's ISIN (required) |
| `--type` | `dividendo`, `jcp`, `rendimento`, `provento_dinheiro`, `desdobramento`, `grupamento` or `bonificacao` |
| `--com` | Data-com (required) |
| `--value` | Gross value per unit (cash events) |
| `--factor N/D` | Factor (events on shares) |
| `--ex` | Ex date (default: the next trading day in the base after the data-com) |
| `--approval`, `--payment` | Approval and payment dates |
| `--reason` | Reason (required) |

The event enters as `confirmado`, source `manual`.

### 7. Correct or cancel

```sh
didi events replace 1203 --isin BRXXXXACNPR1 --type dividendo --com 2025-04-16 --value 0.36 --reason "value amended in the notice of 2025-04-20"
didi events cancel 1388 --reason "distribution canceled by the company"
```

`replace ID` takes the same flags as `add`: it cancels the old event and records the corrected one in its place, each pointing to the other. `cancel` removes a confirmed event with no replacement. Both apply only to `confirmado` events.

### 8. Import a CSV

For what the sources do not cover (fund distributions of FIIs, distributions before October 2022):

```sh
didi events import-csv rendimentos.csv --reason "fund administrator reports, looked up manually"
```

| Column | Required | Content |
| --- | --- | --- |
| `isin` or `codneg` | One of the two | ISIN, or the ticker (it must match a single ISIN in the base) |
| `type` | Yes | One of the seven types |
| `com_date` | Yes | Data-com |
| `ex_date` | No | Ex date; if missing, it is derived from the base calendar |
| `payment_date` | No | Payment date |
| `approval_date` | No | Approval date |
| `value` | Cash events | Gross value per unit |
| `factor` | Events on shares | `N/D` |
| `note` | No | A remark, stored along with the reason |

Accepted dialects: comma or semicolon separator (detected from the first line), decimal point or decimal comma, dates as `2025-03-31`, `20250331` or `31/03/2025`. Column names are case-insensitive; an unknown column rejects the file.

```text
codneg;type;com_date;payment_date;value;note
XXXX11;rendimento;31/03/2025;14/04/2025;0,85;March report
XXXX11;rendimento;30/04/2025;15/05/2025;0,85;April report
```

The whole file is validated first: one bad line rejects everything. The same file imported again is a `noop`. A line equal to an already confirmed event (same ISIN, data-com and value) is counted as a duplicate and creates nothing. The events enter as `confirmado`, source `manual`, and the file is kept in `~/.didi/originals/manual`.

### 9. Check the coverage

```sh
didi events coverage
```

Illustrative output:

```text
revision 412 · confirmed events 2021-03-10 → 2026-12-15 · open proposals 3 · orphan ISIN 40 · unsettled refiled acts 2 · reviewed pairs 1
SOURCE   TYPE               STATUS      COUNT
cvm_ipe  provento_dinheiro  cancelado   51
cvm_ipe  provento_dinheiro  confirmado  830
manual   grupamento         confirmado  1

DOCUMENTS  STATUS    COUNT
cvm_ipe    imported  640
cvm_ipe    pending   12
gap: Cash distributions (dividends, JCP) are structured at the CVM only since October 2022; ...
gap: 12 CVM document(s) could not be read (...; see `didi events pending`): ...
```

The `gap:` lines are the known gaps of the base. Read them before trusting a yield or an adjusted return. The meaning of `unsettled refiled acts` and `reviewed pairs` is in the section on refilings.

## Provenance and audit trail

- Each CVM event points to its source document (protocol, version, line) and the PDF is kept in `~/.didi/originals/cvm`.
- **Source events are never edited.** A correction creates a manual event and cancels the previous one, with pointers between the two (`supersedes_id` on the new one, `superseded_by` on the old one).
- Every manual action requires `--reason`. The reason and the state before and after go to the audit trail (the `event_changes` table).
- Every change that affects results increments the base **revision**. Responses state the revision they were computed at.

## Refilings and duplicates

Companies redo the distributions form (formulário de proventos) often: the payment date changed, the value per share was recalculated, there was a mistake. Each resubmission is a new document. Without care, the same distribution would be counted twice, and the yield and the adjusted return would come out inflated. Didi handles this with three rules, applied at import.

**A new version of the same protocol.** When a higher version of an already imported document arrives, the events of the previous version become `cancelado`, pointing to the new ones, and the old document becomes `superseded`.

**An exact duplicate across documents.** The same ISIN, the same data-com and the same gross value in **different documents** are the same line repeated. The repetition is counted ("repeated lines") and creates no event; the first one imported stands.

**A refiling of the same act under another protocol.** An "act" (a corporate act, ato societário) is identified by ISIN, approval date and data-com. The payment date is left out on purpose: changing the schedule is the most common reason to refile. When the same act appears in different versions of the form, under different protocols:

1. the lines of the **higher version** are the ones that stand;
2. each line of a lower version is paired with the line of the higher version with the **closest value**, provided the difference is at most **10%**, one to one;
3. the paired line of the lower version becomes `cancelado`, pointing to the one that replaced it.

The order of arrival does not matter: a lower version that arrives later is born canceled.

### Lines of the same document are never duplicates

A single document can carry several identical lines that are different distributions: installments of the same value with different payment dates, or the same value for different base periods. Didi never treats two lines of the same document as duplicates of each other.

### What the rule leaves to a person

The rule does not decide, and leaves both events `confirmado`, when:

- the line of the lower version has no pair within the 10% (or the closest line has already been used by another one);
- two events have the same ISIN, data-com and payment date, and almost equal values (a difference of at most 0.01%), but come from the same version of the form or have no document.

The same version under different protocols is not a refiling: they are distinct forms of the same day (one for the dividend, another for the JCP, for example), and both stand. Manual events and detector events never enter the pairing.

These cases require reading the documents. No automatic rule settles them: sometimes it is a value correction, sometimes they are two distributions of the same act.

### `events dedup`

```sh
didi events dedup --dry-run     # shows what would be done, without changing anything
didi events dedup               # applies it
```

`dedup` applies the same rules to the whole base. It exists for bases loaded by a version of Didi that predates these rules, and you can run it as many times as you like: the second run changes nothing. With `--dry-run`, neither the base nor the revision changes.

Illustrative output:

```text
dry run: nothing was changed; the counts say what `didi events dedup` would do
3 duplicate group(s), 3 exact duplicate(s) cancelled, 5 event(s) replaced by a refiling of the same act, 0 line(s) of one document restored, 1 pair(s) already reviewed as distinct, base revision 412
review BRXXXXACNOR1 com 2025-12-19 pay 2026-01-15: #1312 1.20000000000 vs #1313 0.63000000000 — same act refiled (version 1 → 2) but values differ by 47.5% or the refiled line is already taken: not paired (settle with: didi events cancel ID --reason ... | didi events distinct ID_A ID_B --reason ...)
```

Each `review` line is a pair the rule does not decide. "Restored" are lines of a single document that an old version of the command canceled by mistake and that go back to `confirmado`.

### Settling a pair

Open the two PDFs and decide. They are in `~/.didi/originals/cvm`, named `PROTOCOL-vVERSION.pdf`; the DOC column of `didi events list` carries the document id, and `didi --json events docs --status imported` shows, for each id, the protocol, the version and the file path (`stored_path`).

```sh
# it is the same distribution, with the value corrected: cancel the one that does not stand
didi events cancel 1312 --reason "form v2 corrects the value per share; same base period"

# they really are two distributions: record that the pair was reviewed
didi events distinct 1312 1313 --reason "different base periods: annual and fourth quarter"

# you changed your mind: hand the pair back to the rules
didi events distinct 1312 1313 --reason "mistaken review" --withdraw
```

`distinct` does not change the events: it writes to the audit trail that the two are distinct distributions, and the pair stops being paired by the rule and stops appearing in the review list. It requires two different events, of the same ISIN, both `confirmado`. The mark applies to the pair, not to the act: another line that shows up later follows the rules.

### What the coverage says

| Field in `didi events coverage` | Meaning |
| --- | --- |
| `unsettled refiled acts` (`unsettled_refiled_acts` in the JSON) | Acts with a refiling still open: lines that `dedup` would replace, or pairs nobody has reviewed. While it is greater than zero, the same distribution may be counted twice, and a `gap:` line warns that yields and accumulated distributions may be overstated |
| `reviewed pairs` (`reviewed_pairs`) | Pairs that a person declared distinct with `events distinct` |
| Pending documents note | How many CVM documents could not be read, by filing year. The distributions declared only in them are missing from the base, which **understates** distributions and adjusted returns around those dates |

The two gaps pull in opposite directions: an open refiling counts too much, a pending document counts too little. The ideal is `unsettled refiled acts` at zero and a known list of pending documents.

## Adjusted series

```sh
didi adjusted PETR4 --from 2024-01-01
didi query PETR4 --adjusted --from 2024-01-01      # the same command
didi adjusted PETR4 --mode stock --all
```

The adjusted series answers: "what would that day's price be worth, in today's terms?". It multiplies the prices before each ex date by a factor, working backward, so that the series is continuous.

| Event | Factor applied to prices before the ex date |
| --- | --- |
| Cash | `(Pcom − D) / Pcom`, where `Pcom` is the instrument's own close on the data-com and `D` is the gross distribution (multiplied by the line's `fatcot`). Several distributions with the same ex date form a single factor |
| Split, bonus issue, reverse split | old quantity / new quantity |

Traded quantities are adjusted only by events on shares; the financial volume does not change.

### Modes

| `--mode` | Applies | Use it to |
| --- | --- | --- |
| `all` (default) | Events on shares and cash distributions | Compare returns including what was distributed |
| `stock` | Only splits, reverse splits and bonus issues | See the continuous price, without building distributions in |

### Flags

| Flag | Effect |
| --- | --- |
| `--from`, `--to` | Date range, inclusive |
| `--mode all\|stock` | Adjustment mode |
| `--strict` | Fails if any stretch cannot be adjusted |
| `--bdi`, `--market` | Filters by BDI code and by market type |
| `--limit`, `--cursor`, `--all` | Pagination: rows per page, continue from a cursor, or go on to the end |

Illustrative output:

```text
DATE        TICKER  CLOSE  FACTOR        ADJ CLOSE  ADJ OPEN   ADJ HIGH   ADJ LOW    QTY      ADJ QTY
2024-01-02  XXXX4   20.00  0.9000000000  18.000000  17.910000  18.180000  17.820000  1000000  1000000
2024-01-03  XXXX4   20.40  0.9000000000  18.360000  18.000000  18.450000  17.990000  1200000  1200000
2 rows · mode all · revision 412 · 1 event(s) applied
  event #1150 dividendo BRXXXXACNPR1 ex 2024-04-17 value 2.00000000000 factor -
```

The response always lists the events used (`events_used` in the JSON), the mode and the revision.

### Unadjustable stretches (`unadjustable`)

Sometimes an event cannot become a factor:

- a cash distribution with no quote for the instrument on the data-com;
- the quote's currency differs from the event's currency;
- a cash event with no value, or an event on shares with no factor;
- distributions that add up to the data-com close or more.

In that case Didi **does not guess**. Every row before that event's ex date comes out with `adjustable=false` and no adjusted prices (in the table, `(n/a)` in the FACTOR column), and the response lists the stretch in `unadjustable`, with the reason and the event id:

```text
  unadjustable 2019-01-02 → 2021-06-28: no observation of this instrument on com date 2021-06-28 (event #77)
```

With `--strict`, any such stretch turns the query into an error, which is useful in scripts that cannot go on with a partial series.

### Clipping (`clipped`)

The indicators, the signals and the comparisons that use the adjusted series do not mix adjusted rows with unadjusted ones. When there is an unadjustable stretch, they compute only over the most recent adjustable stretch and declare `clipped: true`, with the reason in `clip_reason` and the range actually used in `covered`. A clipped result covers **less** than you asked for; check the range before using the number. See [Indicators and benchmarks](analytics.md).

### What the adjusted series is not

- **It is a derived view.** None of it is stored: it is recomputed on every query from the raw series (série bruta) and the `confirmado` events. If an event is confirmed, corrected or canceled, the adjusted values change; the `revision` and the list of events used tell you what the calculation was made with. The raw series never changes (`didi query` without `--adjusted`).
- **It is not net total return.** Distributions enter at their gross value, with no tax and no reinvestment.
- **It depends on the coverage.** Before October 2022 only the distributions you registered enter; for FIIs, BDRs and ETFs, only what you imported. A period with no events in the base is adjusted as if nothing had been distributed.
- Proposals (`proposto`) are ignored until they are confirmed.

## See also

- [Data sources, limits and legal notice](data-sources.md)
- [Indicators, benchmarks and real return](analytics.md)
- [Portfolio](portfolio.md): how confirmed events enter the position and the estimated distributions
- [Command-line reference](cli.md)
- [Phase 6 PRD — corporate events](../design/PRD-F6-EVENTOS.md) (in Portuguese): the reasoning behind the rules (§6 and §14)
