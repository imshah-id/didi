# Portfolio

**Language:** [Português](../pt/portfolio.md) · English

This page shows how to record your purchases, sales and distributions (proventos) in Didi and how to read what it computes from them: position, average cost, cash, income, performance and sales by month. It is for anyone who wants to follow their own portfolio (carteira) on their own machine, knowing what is a recorded fact and what is an estimate. Didi does not recommend trades and does not compute tax.

## The model in one sentence

**The movements (movimentações) you record are the only facts.** Position, average cost (preço médio), cash and results are not stored anywhere: they are derived on every query, from your movements, the quotes in the base (the local database) and the **confirmed** corporate events (see [Corporate events](events.md)).

Practical consequences:

- If you confirm a split (desdobramento) today, the position on every date starts to reflect it, without you editing anything.
- A movement is never edited or deleted: to correct it, you cancel it (with a reason) and record another one.
- Every write reprocesses the whole ledger. A sale larger than the position, on any date, is rejected and nothing is written; the same goes for a withdrawal larger than the cash balance.
- Nothing is estimated silently. Whatever is an assumption is declared in the response (see [Declared assumptions](#declared-assumptions-you-need-to-read)).

The decisions behind this design are in [ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md) (in Portuguese).

## Before you start

The portfolio uses the quotes and the events in your base. Import the quotes first ([Getting started](getting-started.md)): a ticker that does not exist in the base on the trade date cannot be recorded.

## Movement types

| Type | Quantity | Position cost | Cash |
| --- | --- | --- | --- |
| `compra` (buy) | +q | +(q × price + fees) | −(q × price + fees) |
| `venda` (sell) | −q | −(q × average cost); the realized result is q × price − fees − q × average cost | +(q × price − fees) |
| `subscricao` (subscription) | +q | +(q × issue price + fees) | −(q × issue price + fees) |
| `transferencia_entrada` (transfer in) | +q | + the cost you state | unchanged |
| `transferencia_saida` (transfer out) | −q | −(q × average cost) | unchanged |
| `venda_fracao` (fraction sale) | clears the pending fraction (fração pendente) of an event | −(cost of the fraction) | + amount credited |
| `provento_recebido` (distribution received) | unchanged | unchanged | + amount received |
| `aporte` (deposit) / `retirada` (withdrawal) | unchanged | unchanged | ± amount (external flow) |

There are no short positions, day trades, securities lending, options, forwards, fixed income or foreign currency.

## Recording movements

Every movement requires `--date` (the trade date, which cannot be in the future).

```sh
# buy, sell and subscription: TICKER QUANTITY @ PRICE
didi portfolio add compra PETR4 100 @ 36.50 --date 2024-03-05 --fees 4.90
didi portfolio add venda  PETR4  50 @ 40.10 --date 2024-09-12
didi portfolio add subscricao PETR4 10 @ 30.00 --date 2024-10-01

# custody transfer: the incoming one requires the acquisition cost
didi portfolio add transferencia_entrada VALE3 200 --value 12400.00 --date 2024-02-01
didi portfolio add transferencia_saida VALE3 200 --date 2025-02-01

# auction of the fraction left by an event on shares (the id is the event's)
didi portfolio add venda_fracao MGLU3 --event 2675 --value 4.20 --date 2024-06-10

# what actually landed in the account (replaces the estimate)
didi portfolio add provento_recebido PETR4 --value 21.25 --date 2025-03-20

# explicit cash flow
didi portfolio add aporte 5000 --date 2024-03-01
didi portfolio add retirada 300 --date 2024-12-20
```

| Flag | Effect |
| --- | --- |
| `--date` | Trade date (required) |
| `--fees` | Brokerage and exchange fees, as stated on the trade confirmation (only for buys, sells, subscriptions and transfers) |
| `--value` | Cash amount (`aporte`, `retirada`, `provento_recebido`, `venda_fracao`) or cost (`transferencia_entrada`) |
| `--event` | Id of the event on shares (`venda_fracao`) |
| `--isin` | ISIN instead of the ticker |
| `--account` | Broker or account, free text |
| `--note` | Free remark |
| `--reason` | Note for the audit trail |
| `--portfolio` | Portfolio name (default `principal`) |

On how the instrument is identified:

- The ticker is resolved to the **ISIN** (the instrument's international code) it had in the base on the trade date, and the position is grouped by ISIN. A ticker change does not split the position.
- An odd-lot (fracionário) ticker (`PETR4F`) that does not exist in the base is resolved through the round-lot (lote-padrão) ticker (`PETR4`).
- If the ticker is ambiguous on that date, the command asks for `--isin`. Didi does not choose for you.

Illustrative output:

```text
movement #1 recorded: 2024-03-05 compra PETR4 BRPETRACNPR6 qty 100 price 36.50 fees 4.90 value  (revision 413)
```

## Importing a file

### Didi CSV

```sh
didi portfolio import movimentos.csv --reason "personal spreadsheet up to 2024"
```

| Column | Content |
| --- | --- |
| `date` | Trade date (required): `2024-03-05`, `20240305` or `05/03/2024` |
| `type` | Movement type (required) |
| `isin` or `codneg` | ISIN or ticker, for the types that have an instrument |
| `quantity` | Whole quantity |
| `price` | Unit price |
| `fees` | Fees |
| `value` | Cash amount or cost, for the types that use `--value`; in buys, sells and subscriptions it is ignored (quantity × price applies) |
| `account`, `note` | Free text |
| `event_id` | Event id (`venda_fracao`) |

The separator can be a comma or a semicolon (detected from the first line). Values accept `36.50`, `36,50`, `1.234,56` and `R$ 36,50`. Column names are case-insensitive; an unknown column rejects the file.

```text
date;type;codneg;quantity;price;fees;value
05/03/2024;compra;PETR4;100;36,50;4,90;
12/09/2024;venda;PETR4;50;40,10;;
01/03/2024;aporte;;;;;5000
```

Import rules, the same for every format:

- The whole file is validated and reprocessed in a single transaction: one bad line, or a sale larger than the position, rejects everything.
- The same file imported again is a `noop`.
- A line equal to a movement already recorded another way (same portfolio, date, type, ISIN, quantity, price and value) counts as a duplicate and is skipped. That is why you can import files of overlapping periods one after the other.
- Two equal lines inside the **same** file are both recorded (two executions of the same order).
- The original file is kept in `~/.didi/originals/portfolio`.

### B3 Área do Investidor statements

```sh
didi portfolio import negociacao-2025.xlsx --format b3
didi portfolio import movimentacao-2025.xlsx --format b3
```

`--format b3` accepts the two statements you export from the Área do Investidor, as `.xlsx` or `.csv`. Didi tells one from the other by the header.

> **Warning.** The layouts of the two statements were implemented from the documentation and from known exports, and **have not yet been validated against real files**. If your file has a column Didi does not know, the import is rejected with the list of unknown columns, instead of guessing. Check the result with `didi portfolio movements` and `didi portfolio positions` after the first import.

**"Negociação" (trading) statement** (columns `Data do Negócio`, `Tipo de Movimentação`, `Mercado`, `Prazo/Vencimento`, `Instituição`, `Código de Negociação`, `Quantidade`, `Preço`, `Valor`):

| Line | Becomes |
| --- | --- |
| `Compra` or `Venda` in the cash market (mercado à vista) or the odd-lot market | `compra` or `venda` on the trade date; `Instituição` becomes the account |
| Other markets (options, forwards...) | Skipped and listed |
| A type other than buy and sell | Rejects the file |

This statement **carries no fees**. The movements enter without `fees`, the average cost leaves them out and the output warns you. Didi never estimates fees.

**"Movimentação" (account activity) statement** (columns `Entrada/Saída`, `Data`, `Movimentação`, `Produto`, `Instituição`, `Quantidade`, `Preço unitário`, `Valor da Operação`). It lists everything that went through custody, and the base already applies almost all of it another way. Importing it line by line would double the position and the cash, so each kind of line follows a reconciliation rule:

| Line (`Movimentação` column) | What Didi does |
| --- | --- |
| `Dividendo`, `Juros Sobre Capital Próprio`, `Rendimento` (also with `- Transferido`), credit | Becomes `provento_recebido` on the credit date, for the operation amount. It replaces the estimate of the matching event |
| The same types, debit (reversal) | Skipped and listed |
| `Transferência - Liquidação` | Skipped and counted: it is the settlement of a trade that the "Negociação" statement carries with the right date. With `--with-trades`, a credit becomes `compra` and a debit becomes `venda` **on the settlement date**, with a note saying so; an equal trade already recorded in the previous five days counts as a duplicate |
| `Transferência`, debit and credit of the same instrument, date and quantity | A change of broker: the position does not change, both lines are skipped |
| `Transferência`, unpaired debit | Becomes `transferencia_saida` |
| `Transferência`, unpaired credit | Skipped, with the command to run: the statement does not carry the acquisition cost (`add transferencia_entrada ... --value COST`) |
| `Desdobro`, `Grupamento`, `Bonificação em Ativos` | Never becomes a movement: the base applies the confirmed event. The line is **checked** against the instrument's events: if there is a confirmed event, it appears in `reconciled`; if there is only a proposal or no event, a warning comes out |
| `Fração em Ativos` | Skipped (the fraction already stays pending on the event) |
| `Leilão de Fração`, credit | Becomes `venda_fracao` of the instrument's oldest pending fraction |
| `Atualização`, `Incorporação`, `Cisão` | Skipped, with a warning for you to check the position |
| Subscription rights and receipts | Skipped; record `subscricao` when the shares are credited |
| A product that is not a B3 ticker (Tesouro, CDB, LCI, funds) | Skipped as a product outside the base |
| Anything else | Skipped and listed as outside the model |

Nothing is estimated and nothing is posted twice. An unknown line does not reject the file (this statement is an open catalog); an unknown column does.

Illustrative output:

```text
completed movimentacao-2025.xlsx (b3 movimentacao) → principal: 42 line(s) · 9 movement(s) created · 0 duplicate(s) · 31 skipped · 2 reconciled · base revision 420
skipped: line 7: Transferência - Liquidação Credito PETR4 - PETROBRAS PN on 2025-01-08: settlement of a trade: import the Negociação extract (trade dates), or pass --with-trades to record it on the settlement date
reconciled: line 19: Dividendo · 100 × 0,25 PETR4 25.00 on 2025-03-20 replaces the estimate of event #901 (dividendo, 100 × 0.25000000000 = 25.00)
warning: 20 'Transferência - Liquidação' line(s) skipped: trades come from the Negociação extract with their trade dates (or pass --with-trades to record them on the settlement date)
```

Always read the `skipped`, `reconciled` and `warning` lines: they tell you what was left out and what you still need to enter by hand. The full rule is in the [portfolio PRD, §7.4](../design/PRD-F11-CARTEIRA.md) (in Portuguese).

## Querying

Every command below accepts `--portfolio NAME` and `--json`. In JSON, the response carries `warnings` (what applies to this result) and `notes` (the conventions that always apply).

### Recorded movements

```sh
didi portfolio movements --from 2024-01-01
didi portfolio movements --all          # includes the canceled ones
```

It is the raw list of what you recorded, with id, source and status.

### Positions

```sh
didi portfolio positions
didi portfolio positions --at 2024-12-30
```

Illustrative output:

```text
portfolio principal · at 2024-12-30 · revision 420
TICKER  QTY  AVG      COST     LAST   DATE        VALUE    UNREAL  REALIZED  INCOME  FRACTIONS
PETR4   50   36.5490  1827.45  38.00  2024-12-30  1900.00  72.55   177.55    65.00
cash 2070.00 · market value 1900.00 · total 3970.00 · cost 1827.45 · unrealized 72.55 · realized 177.55 · income 65.00 (estimated 65.00, recorded 0.00)
deposits 3654.90 (implicit 3654.90) · withdrawals 0.00 · 0 event(s) applied
```

- `AVG` is the **portfolio's average cost**: total cost ÷ quantity, including the fees you stated. It only matches the average cost for tax purposes if the portfolio contains every position of the same taxpayer (CPF) at every broker.
- `LAST` and `DATE` are the last close up to the reference date. Without `--at`, the reference is the last observation in the base.
- `FRACTIONS` shows pending fractions and the id of the event that generated them.
- Closed positions appear in `closed` lines, with the realized result.

### Statement

```sh
didi portfolio statement --from 2024-01-01
```

It shows, in date order, the movements, the events applied, the distributions credited and the flows, with the running cash balance. Lines marked `[implicit]` are implicit deposits; `[estimated]` are estimated distributions.

### Income

```sh
didi portfolio income --from 2024-01-01
didi portfolio income --from 2024-01-01 --by type      # or month, isin
```

Each line carries gross, withholding tax (IRRF) and net, and a status:

| Status | Meaning |
| --- | --- |
| `estimated` | Computed: confirmed cash event × your position on the data-com (the last day on which a buyer still gets the right to the distribution), credited on the payment date |
| `estimated (ex date)` | The event has no payment date; the credit was posted on the ex date |
| `recorded` | A `provento_recebido` you recorded; it stands for the amount you stated |
| `superseded` | An estimate replaced by a `provento_recebido`; it is shown for transparency and stays out of the totals |

Rules of the estimate:

- `dividendo` (dividend) and `rendimento` (fund distribution) enter **gross**.
- `jcp` (interest on equity, juros sobre capital próprio) enters **net of the tax withheld at source**, at the rate in force on the payment date: 15% through December 31, 2025 and 17.5% from January 1, 2026. It is a mechanical withholding, not a tax computation.
- `provento_dinheiro` (cash distribution; the source did not say whether it is a dividend or JCP) enters gross, with a warning: if it was JCP, the amount received was lower.
- A `provento_recebido` replaces, among the estimates of the same instrument credited within 7 days, the one with the closest value, one to one.

For real-estate funds (FIIs), BDRs and ETFs there is an estimate only if you have imported the events (`didi events import-csv`).

### Performance

```sh
didi portfolio performance
didi portfolio performance --from 2024-01-01 --benchmark CDI --real
didi portfolio performance --cash-mode none --rolling
```

Two measures answer different questions:

| Measure | Question | How |
| --- | --- | --- |
| **TWR** (time-weighted return) | "How did the assets do, regardless of when I put money in?" | Chains the daily returns; the day's deposits and withdrawals enter at the start of the day and count neither as gain nor as loss |
| **MWR** (money-weighted return, XIRR) | "How did **my money** do?" | The annual rate that equates the deposits, the withdrawals and the final value; it gives more weight to the periods when more money was invested |

Example: if you deposited a lot shortly before a drop, the TWR can be positive and the MWR negative. Both are right; they measure different things. When the MWR has no solution, the output shows `n/a` and the reason.

CAGR (compound annual growth rate), volatility and drawdown (the fall from the peak) come from the daily TWR series, with the same conventions as `didi indicators` ([Indicators](analytics.md)).

| Flag | Effect |
| --- | --- |
| `--from`, `--to` | Window. Default: from the first movement to the last observation in the base. A `--from` before the first movement is clipped, with a warning |
| `--benchmark` | Compares with `CDI` (the Brazilian interbank deposit rate), `SELIC` or a ticker in the base (`BOVA11` as an approximation of the Ibovespa). The comparison covers the dates common to both series and says which |
| `--real` | Deflates the TWR by the IPCA (the official consumer price index) over whole months. If the IPCA of the last month has not been published yet, the window is clipped and the output says `CLIPPED` |
| `--cash-mode implicit` (default) | The portfolio is positions + cash at 0%. External flows are the deposits and withdrawals, explicit and implicit |
| `--cash-mode none` | Only the assets: each purchase is an inflow, each sale and each distribution is an outflow. Cash is left out |
| `--rolling` | Prints the daily rows (market value, cash, value, flow, return, index, drawdown) |

`--benchmark` and `--real` need the Banco Central series: run `didi rates update` first.

Illustrative output:

```text
portfolio principal · 2024-03-05 → 2024-12-30 (base 2024-03-04) · 207 trading days · cash mode implicit · revision 420
value         0.00 → 3970.00
flows         deposits 3654.90 (implicit 3654.90) · withdrawals 0.00 · net 3654.90
result        315.10 = realized 177.55 + income 65.00 + unrealized 72.55
TWR           +8.62%   CAGR +10.60% a.a.
MWR (XIRR)    +10.55% a.a.
volatility    21.50% a.a. · max drawdown -9.80% (2024-05-20 → 2024-06-14) · best/worst day +3.10% / -4.20%
vs CDI        +8.62% (portfolio) vs +8.90% · excess -0.28 pp · relative -0.26% · 206 common dates 2024-03-04 → 2024-12-27
TWR: flows at the start of the day; MWR: annual XIRR; cash at 0%; estimated income and implicit deposits declared; not a recommendation (ADR-0001), not a tax computation (ADR-0002)
```

In the default mode, idle cash earns 0%. A portfolio with a lot of cash tends to stay below the CDI for that reason alone; `--cash-mode none` shows the assets on their own.

### Sales by month and class

```sh
didi portfolio sales --year 2025
didi portfolio sales --from 2025-01-01 --to 2025-06-30
```

It lists each sale (and each fraction auction) with gross, fees, net, average cost written off and result, and then adds them up **by month and by asset class**. In the table, `*` marks a class you pinned and `?` marks fees that were not stated.

**This is an input, not a tax computation.** The sum is by month and by class because the tax rules differ by class and look at the total sold in the month. But Didi does not know your sales at other brokers or in other portfolios, the exemptions, the offsetting of losses or the day-trade rules, and the average cost is the portfolio's, not necessarily the one for tax purposes. Use the numbers as a starting point for your own work or your accountant's.

## Asset classes

```sh
didi portfolio classes                  # the class of each instrument in the ledger
didi portfolio class XXXX11             # looks up one instrument
didi portfolio class XXXX11 fii --note "fund bylaws"
didi portfolio class XXXX11 --unset     # undoes the correction
```

The classes are `acao` (share), `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota` (fund unit), `direito` (right), `recibo` (receipt), `bonus` (warrant) and `desconhecida` (unknown).

The class comes from a fixed rule over two fields of the B3 files: the instrument's specification (`especi`: ON, PN, UNT, CI...) and the history of BDI codes (the code B3 uses to group instruments, by kind of instrument/lot) the ISIN has gone through. Two limits:

- **`cota` means undetermined.** Since October 28, 2025 B3 lists FIIs, Fiagros and ETFs side by side under BDI 14, and the base cannot tell apart a fund unit that appeared after that. Pin the class with `didi portfolio class TICKER fii|fiagro|etf`.
- **`etf` does not separate fixed-income ETFs from equity ETFs**, which are taxed differently.

The manual correction (`override`) is a fact you declared and it is stored, with the note. The output shows what the rule would say.

## Several portfolios

```sh
didi portfolio create filhos --desc "the kids' portfolio"
didi portfolio list
didi portfolio add compra BOVA11 10 @ 120.00 --date 2025-02-03 --portfolio filhos
didi portfolio positions --portfolio filhos
```

The `principal` portfolio is created on first use and is the one used when you do not pass `--portfolio`. The others must be created first with `create` (a name of 1 to 40 characters: letters, digits, `.`, `_` or `-`). Each portfolio has its own ledger, its own average cost and its own cash.

## Canceling a movement

```sh
didi portfolio cancel 17 --reason "entered twice"
```

Nothing is deleted. The movement gets the status `cancelado` (canceled), with the reason, and stays visible in `didi portfolio movements --all`. The ledger is reprocessed without it; if the cancellation would leave a later sale without a position, it is rejected. To correct a value, cancel and record again.

## Declared assumptions you need to read

The portfolio results depend on assumptions. Each one appears in the output; do not ignore them when you pass a number on.

| Assumption | Where it appears | What it means |
| --- | --- | --- |
| **Implicit deposit** | `implicit` in the totals of `positions` and `performance`; `[implicit]` in the statement; `implicit: true` in the JSON flows | A purchase without a cash balance generates, on the same date, a deposit of the amount that was missing. If you only record purchases and sales, every deposit will be implicit. Record `aporte` and `retirada` to get a faithful picture of the account |
| **Cash at 0%** | Last line of `performance` | The cash balance earns nothing |
| **Estimated distribution** | `estimated` in `income`; `[estimated]` in the statement; `estimated: true` in the JSON | Computed from event × position; it is not what landed in the account. It depends on the base having the confirmed event. Record `provento_recebido` to replace it |
| **Missing fees** | A warning per instrument in `positions`; `?` in `sales`; `fees_informed: false` in the JSON | Some purchase or sale came without fees (the B3 statement does not carry them). The average cost leaves them out; Didi never estimates fees |
| **Stale quote** | `stale_days` per position in the JSON; a warning when it exceeds 10 business days | The instrument has no quote on the reference date and was valued at the last close available. An instrument with no quote at all up to the date is not valued |
| **Pending fraction** | The `FRACTIONS` column in `positions` | A split, reverse split (grupamento) or bonus issue (bonificação) left a non-whole part, which stays pending until you record `venda_fracao` with the auction amount |
| **Bonus issue with no declared value** | Warning | The position cost does not increase (lower average cost, higher realized gain). Correct it with `transferencia_entrada` for the cost assigned |
| **Event not applied** | Warning | A confirmed event with no ex date or no factor, or a distribution with neither a payment date nor an ex date, does not enter |

Remember too that only **confirmed** events enter: a detector proposal not yet confirmed does not change the position.

## Privacy

Your portfolio is personal data and stays only on your machine, in the same local database (`~/.didi`). Didi sends nothing out.

Two points to watch:

- **Assistants (MCP).** The portfolio tools are on by default in the MCP server, and whatever the assistant reads goes through the AI service you use. To hide them: `didi mcp --no-portfolio`. See [MCP](mcp.md).
- **HTTP API.** `didi serve` exposes the portfolio routes on `127.0.0.1`, without authentication. To hide them: `didi serve --no-portfolio`. If you use `--allow-remote`, the portfolio goes along, unless you pass `--no-portfolio`. See [HTTP API](http-api.md).

`didi backup` includes the portfolio: keep the copy with the same care ([Backup](backup.md)).

## Exporting

Every command accepts `--json`. `positions`, `statement`, `income`, `sales`, `classes` and `performance --rolling` accept `--csv`; `--locale br` switches to semicolons and decimal commas. Global flags come before the command:

```sh
didi --csv --locale br portfolio income --from 2025-01-01 > proventos-2025.csv
```

## See also

- [Corporate events and adjusted series](events.md)
- [Indicators, benchmarks and real return](analytics.md)
- [Data sources, limits and legal notice](data-sources.md)
- [ADR-0002 — average cost, implicit cash, tax left out](../design/adr/0002-carteira-custo-caixa-imposto.md) (in Portuguese)
- [Phase 11 PRD — portfolio](../design/PRD-F11-CARTEIRA.md)
