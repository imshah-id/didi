package portfolio

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/phbpx/didi/internal/events"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// The custody extract ("Movimentação") of the B3 investor area (RF-42,
// PRD-F11 §7.4). It lists everything that went through custody, most of
// which the base already applies (confirmed events) or already imported
// (the trading extract), so each line kind follows a reconciliation rule
// instead of becoming a movement. Unknown columns reject the file; unknown
// line kinds are skipped and listed, because this extract is an open
// catalogue (Tesouro, CDB, lending...).
//
// Layout assumed (not confirmed against a real file, like the trading one):
//
//	Entrada/Saída | Data | Movimentação | Produto | Instituição | Quantidade | Preço unitário | Valor da Operação
var b3MovColumns = map[string]string{
	"entrada/saida":     "flow",
	"data":              "date",
	"movimentacao":      "kind",
	"produto":           "product",
	"instituicao":       "account",
	"quantidade":        "quantity",
	"preco unitario":    "price",
	"valor da operacao": "value",
	"valor":             "value",
}

var b3MovRequired = []string{"flow", "date", "kind", "product"}

// Income kinds, before an optional " - transferido" suffix.
var b3IncomeKinds = map[string]string{
	"dividendo":                     events.TypeDividend,
	"juros sobre capital proprio":   events.TypeJCP,
	"rendimento":                    events.TypeIncome,
	"juros sobre o capital proprio": events.TypeJCP,
}

// Stock-event kinds the base applies itself, with the event type to reconcile against.
var b3StockKinds = map[string]string{
	"desdobro":              events.TypeSplit,
	"desdobramento":         events.TypeSplit,
	"grupamento":            events.TypeReverseSplit,
	"bonificacao em ativos": events.TypeBonus,
	"bonificacao":           events.TypeBonus,
}

const (
	b3KindSettlement = "transferencia - liquidacao"
	b3KindTransfer   = "transferencia"
	b3KindFraction   = "fracao em ativos"
	b3KindAuction    = "leilao de fracao"
)

// eventCheck is a stock-event line to reconcile against the base's events.
type eventCheck struct {
	line   int
	kind   string // as written
	evType string
	codneg string
	date   civil.Date
	qty    string
}

// movParsed is what the custody adapter adds to parsedFile.
type movParsed struct {
	deferred  []parsedRow   // venda_fracao lines, resolved against the book after the other lines
	checks    []eventCheck  // stock events to reconcile
	incomeQty map[int]int64 // line -> units the extract says were paid
	settled   int           // settlement lines skipped (no --with-trades)
}

// tickerRe is a B3 ticker: 4 alphanumerics starting with a letter, 1–2 digits, optional suffix (PETR4, HGLG11, A1MD34, PETR4F).
var tickerRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{3}[0-9]{1,2}[A-Z]?$`)

// parseB3Movimentacao reads the custody extract from the decoded grid.
func parseB3Movimentacao(grid [][]string, hdr int, portfolio string, withTrades bool) (*parsedFile, error) {
	col, err := b3Header(grid[hdr], b3MovColumns, b3MovRequired, ExtractMovimentacao)
	if err != nil {
		return nil, err
	}
	get := func(row []string, field string) string {
		i, ok := col[field]
		if !ok || i >= len(row) {
			return ""
		}
		s := strings.TrimSpace(row[i])
		if s == "-" {
			return ""
		}
		return s
	}
	pf := &parsedFile{lenient: true, mov: &movParsed{incomeQty: map[int]int64{}}}
	mv := pf.mov

	type transfer struct {
		line   int
		credit bool
		n      NewMovement
	}
	var transfers []transfer

	for i := hdr + 1; i < len(grid); i++ {
		row := grid[i]
		line := i + 1
		if isBlank(row) {
			continue
		}
		kindRaw := get(row, "kind")
		kind := foldKey(kindRaw)
		flow := foldKey(get(row, "flow"))
		credit := strings.HasPrefix(flow, "cred") || strings.HasPrefix(flow, "entrada")
		debit := strings.HasPrefix(flow, "deb") || strings.HasPrefix(flow, "saida")
		if !credit && !debit {
			return nil, fmt.Errorf("portfolio: b3: line %d: 'Entrada/Saída' %q is neither Credito nor Debito", line, get(row, "flow"))
		}
		date, err := parseB3Date(get(row, "date"))
		if err != nil {
			return nil, fmt.Errorf("portfolio: b3: line %d: date: %w", line, err)
		}
		product := get(row, "product")
		ticker := strings.ToUpper(strings.TrimSpace(strings.SplitN(product, " - ", 2)[0]))
		skip := func(why string) {
			pf.skipped = append(pf.skipped, fmt.Sprintf("line %d: %s %s %s on %s: %s", line, kindRaw, flowWord(credit), product, date, why))
		}
		if !tickerRe.MatchString(ticker) {
			skip("product outside the base (not a B3 ticker: Tesouro, CDB, LCI, funds...)")
			continue
		}
		account := get(row, "account")
		base := NewMovement{Portfolio: portfolio, CodNeg: ticker, TradeDate: date, Account: account}

		// income
		incomeKind := strings.TrimSpace(strings.TrimSuffix(kind, "- transferido"))
		if _, ok := b3IncomeKinds[incomeKind]; ok {
			if debit {
				skip("debit of an income (reversal) is not modelled; check the following credit")
				continue
			}
			value, err := parseB3Money(get(row, "value"))
			if err != nil || value <= 0 {
				skip("no 'Valor da Operação'")
				continue
			}
			n := base
			n.Type = TypeIncomeReceived
			n.Value = value
			n.Note = kindRaw
			if q := get(row, "quantity"); q != "" {
				if qty, err := parseB3Quantity(q); err == nil {
					mv.incomeQty[line] = qty
					n.Note += fmt.Sprintf(" · %d", qty)
					if p := get(row, "price"); p != "" {
						n.Note += " × " + strings.TrimSpace(strings.TrimPrefix(p, "R$")) // as written: unit values carry more than two decimals
					}
				}
			}
			if err := n.validate(); err != nil {
				return nil, fmt.Errorf("portfolio: b3: line %d: %w", line, err)
			}
			pf.rows = append(pf.rows, parsedRow{line: line, n: n})
			continue
		}

		switch {
		case kind == b3KindSettlement:
			if !withTrades {
				mv.settled++
				skip("settlement of a trade: import the Negociação extract (trade dates), or pass --with-trades to record it on the settlement date")
				continue
			}
			n := base
			if credit {
				n.Type = TypeBuy
			} else {
				n.Type = TypeSell
			}
			if n.Quantity, err = parseB3Quantity(get(row, "quantity")); err != nil {
				return nil, fmt.Errorf("portfolio: b3: line %d: quantity: %w", line, err)
			}
			if n.Price, err = parseB3Money(get(row, "price")); err != nil {
				return nil, fmt.Errorf("portfolio: b3: line %d: price: %w", line, err)
			}
			n.Note = "liquidação (data de liquidação, não do negócio)"
			if err := n.validate(); err != nil {
				return nil, fmt.Errorf("portfolio: b3: line %d: %w", line, err)
			}
			pf.rows = append(pf.rows, parsedRow{line: line, n: n, settled: true})
		case kind == b3KindTransfer:
			n := base
			if n.Quantity, err = parseB3Quantity(get(row, "quantity")); err != nil {
				return nil, fmt.Errorf("portfolio: b3: line %d: quantity: %w", line, err)
			}
			transfers = append(transfers, transfer{line: line, credit: credit, n: n})
		case b3StockKinds[kind] != "":
			mv.checks = append(mv.checks, eventCheck{line: line, kind: kindRaw, evType: b3StockKinds[kind], codneg: ticker, date: date, qty: get(row, "quantity")})
			skip("stock event: the base applies the confirmed event itself (reconciled below)")
		case kind == b3KindFraction:
			skip("the fraction stays pending on the stock event until its auction (Leilão de Fração)")
		case kind == b3KindAuction:
			if debit {
				skip("debit of a fraction auction is not modelled")
				continue
			}
			value, err := parseB3Money(get(row, "value"))
			if err != nil || value <= 0 {
				skip("no 'Valor da Operação'")
				continue
			}
			n := base
			n.Type = TypeFractionSale
			n.Value = value
			n.Note = kindRaw
			mv.deferred = append(mv.deferred, parsedRow{line: line, n: n})
		case kind == "atualizacao" || kind == "incorporacao" || kind == "cisao":
			skip("reorganisation without an event in the base: check the position (didi portfolio positions) and correct with transferencia_entrada/saida if needed")
			pf.warnings = append(pf.warnings, fmt.Sprintf("line %d: %s %s on %s (quantity %s) was not applied: check the position", line, kindRaw, ticker, date, orDash(get(row, "quantity"))))
		case strings.Contains(kind, "subscri") || strings.Contains(kind, "cessao de direitos") || strings.Contains(kind, "direito"):
			skip("subscription rights/receipts are outside the model; record 'subscricao' (quantity @ issue price) when the shares are credited")
		default:
			skip("outside the model")
		}
	}

	// Custody transfers: a debit+credit pair of the same ISIN, date and
	// quantity is a change of broker (no effect on the position).
	byKey := map[string][]int{}
	for i, t := range transfers {
		k := t.n.TradeDate.String() + "|" + t.n.CodNeg + "|" + fmt.Sprint(t.n.Quantity)
		byKey[k] = append(byKey[k], i)
	}
	paired := map[int]bool{}
	for _, idx := range byKey {
		var credits, debits []int
		for _, i := range idx {
			if transfers[i].credit {
				credits = append(credits, i)
			} else {
				debits = append(debits, i)
			}
		}
		for len(credits) > 0 && len(debits) > 0 {
			c, d := credits[0], debits[0]
			credits, debits = credits[1:], debits[1:]
			paired[c], paired[d] = true, true
			pf.skipped = append(pf.skipped, fmt.Sprintf("lines %d and %d: Transferência of %d %s on %s between brokers (%s → %s): position unchanged",
				transfers[d].line, transfers[c].line, transfers[c].n.Quantity, transfers[c].n.CodNeg, transfers[c].n.TradeDate, orDash(transfers[d].n.Account), orDash(transfers[c].n.Account)))
		}
	}
	for i, t := range transfers {
		if paired[i] {
			continue
		}
		if t.credit {
			pf.skipped = append(pf.skipped, fmt.Sprintf("line %d: Transferência (credit) of %d %s on %s without the matching debit: needs the acquisition cost — didi portfolio add transferencia_entrada %s %d --value COST --date %s",
				t.line, t.n.Quantity, t.n.CodNeg, t.n.TradeDate, t.n.CodNeg, t.n.Quantity, t.n.TradeDate))
			continue
		}
		n := t.n
		n.Type = TypeTransferOut
		n.Note = "Transferência (saída de custódia)"
		if err := n.validate(); err != nil {
			return nil, fmt.Errorf("portfolio: b3: line %d: %w", t.line, err)
		}
		pf.rows = append(pf.rows, parsedRow{line: t.line, n: n})
	}
	sort.SliceStable(pf.rows, func(i, j int) bool { return pf.rows[i].line < pf.rows[j].line })

	if len(pf.rows) == 0 && len(pf.skipped) == 0 && len(mv.deferred) == 0 {
		return nil, errors.New("portfolio: b3: the extract has no data lines")
	}
	if mv.settled > 0 {
		pf.warnings = append(pf.warnings, fmt.Sprintf("%d 'Transferência - Liquidação' line(s) skipped: trades come from the Negociação extract with their trade dates (or pass --with-trades to record them on the settlement date)", mv.settled))
	}
	return pf, nil
}

func flowWord(credit bool) string {
	if credit {
		return "(credit)"
	}
	return "(debit)"
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// isSettledDuplicate reports whether a trade equal to the settlement line
// (type, ISIN, quantity, price) was recorded on the settlement date or the
// five days before it — the same trade, imported from the Negociação
// extract with its trade date.
func isSettledDuplicate(ctx context.Context, q store.Querier, pid, importID int64, n NewMovement) (bool, error) {
	var c int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM movements WHERE portfolio_id = ? AND status = 'ativo' AND COALESCE(import_id, 0) <> ? AND type = ? AND isin = ?
		AND quantity = ? AND price = ? AND trade_date BETWEEN ? AND ?`,
		pid, importID, n.Type, n.ISIN, n.Quantity, int64(n.Price), n.TradeDate.AddDays(-5).String(), n.TradeDate.String()).Scan(&c)
	return c > 0, err
}

// reconcileMov runs the custody-extract steps that need the book: fraction
// auctions against pending fractions, stock-event lines against the base's
// events, and recorded incomes against the estimates they superseded. It
// returns the ids of the movements it created (fraction sales).
func (s *Service) reconcileMov(ctx context.Context, q store.Querier, pid int64, res *CSVImportResult, pf *parsedFile, source string, created map[int64]parsedRow) ([]int64, error) {
	mv := pf.mov
	l, err := replay(ctx, q, pid, farFuture)
	if err != nil {
		return nil, err
	}
	var ids []int64
	// Fraction auctions: the oldest pending fraction of the ISIN with ex date ≤ the credit date.
	taken := map[int64]bool{}
	for _, r := range mv.deferred {
		n := r.n
		if err := resolveInstrument(ctx, q, &n); err != nil {
			res.Skipped_ = append(res.Skipped_, fmt.Sprintf("line %d: %v", r.line, err))
			continue
		}
		var pick *PendingFraction
		if p := l.pos[n.ISIN]; p != nil {
			for i := range p.fractions {
				f := &p.fractions[i]
				if taken[f.EventID] || f.ExDate.After(n.TradeDate) {
					continue
				}
				if pick == nil || f.ExDate.Before(pick.ExDate) {
					pick = f
				}
			}
		}
		if pick == nil {
			res.Skipped_ = append(res.Skipped_, fmt.Sprintf("line %d: Leilão de Fração %s %s on %s: no pending fraction in the book (the stock event may be missing or unconfirmed); record 'venda_fracao --event ID --value %s' once it is", r.line, n.CodNeg, n.Value, n.TradeDate, n.Value))
			continue
		}
		taken[pick.EventID] = true
		n.EventID = pick.EventID
		if err := n.validate(); err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		dup, err := isDuplicate(ctx, q, pid, res.ImportID, n)
		if err != nil {
			return nil, err
		}
		if dup {
			res.Duplicates++
			continue
		}
		line := int64(r.line)
		id, err := insertMovement(ctx, q, pid, n, source, &res.ImportID, &line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", r.line, err)
		}
		ids = append(ids, id)
		created[id] = r
		res.Reconciled = append(res.Reconciled, fmt.Sprintf("line %d: Leilão de Fração %s %s on %s ↔ pending fraction %s of event #%d (cost %s)", r.line, n.CodNeg, n.Value, n.TradeDate, pick.Quantity, pick.EventID, pick.Cost))
	}
	if len(ids) > 0 {
		if l, err = replay(ctx, q, pid, farFuture); err != nil {
			return nil, err
		}
	}

	// Stock-event lines against the base's events of the ISIN.
	for _, c := range mv.checks {
		isin, err := resolveISINAt(ctx, q, c.codneg, c.date)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: %s %s on %s: %v", c.line, c.kind, c.codneg, c.date, err))
			continue
		}
		// Any share event of the ISIN around the date, whatever its type: the
		// type of a detector proposal is a guess from the price ratio (a 100%
		// bonus and a 1:2 split look the same), so matching by type would say
		// "no event" while the proposal is there (PRD-F13 §3.2). Rejected
		// proposals are looked at too: the statement may contradict them.
		rows, err := q.QueryContext(ctx, `SELECT id, status, type, COALESCE(ex_date,''), COALESCE(factor_num,0), COALESCE(factor_den,0) FROM events
			WHERE isin = ? AND type IN ('desdobramento','grupamento','bonificacao') AND status IN ('proposto','confirmado','rejeitado') ORDER BY id`, isin)
		if err != nil {
			return nil, err
		}
		type cand struct {
			id       int64
			status   string
			typ      string
			ex       civil.Date
			num, den int64
		}
		var best *cand
		for rows.Next() {
			var x cand
			var ex string
			if err := rows.Scan(&x.id, &x.status, &x.typ, &ex, &x.num, &x.den); err != nil {
				rows.Close()
				return nil, err
			}
			x.ex, _ = civil.Parse(ex)
			if x.ex.IsZero() || daysApart(x.ex, c.date) > 10 {
				continue
			}
			// Confirmed beats proposed beats rejected; then the closest date.
			rank := map[string]int{"confirmado": 3, "proposto": 2, "rejeitado": 1}
			if best == nil || rank[x.status] > rank[best.status] || (best.status == x.status && daysApart(x.ex, c.date) < daysApart(best.ex, c.date)) {
				y := x
				best = &y
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		label := fmt.Sprintf("line %d: %s %s on %s (quantity %s)", c.line, c.kind, c.codneg, c.date, orDash(c.qty))
		factor, differs := "no factor yet", ""
		if best != nil {
			if best.num > 0 && best.den > 0 {
				factor = fmt.Sprintf("%d/%d", best.num, best.den)
			}
			if best.typ != c.evType {
				differs = fmt.Sprintf("; the base has it as %s and the statement as %s", best.typ, c.evType)
			}
		}
		switch {
		case best == nil:
			res.Warnings = append(res.Warnings, label+fmt.Sprintf(": the base has no %s event, nor any other share event, for %s within 10 days — add or confirm it (didi events) or the position stays wrong", c.evType, isin))
		case best.status == "rejeitado":
			res.Warnings = append(res.Warnings, label+fmt.Sprintf(" ↔ event #%d (%s, ex %s, %s) was REJECTED, but the statement shows a %s there: the rejection may be wrong — record the event (didi events add) or the position stays wrong", best.id, best.typ, best.ex, factor, c.evType))
		case best.status != "confirmado":
			res.Warnings = append(res.Warnings, label+fmt.Sprintf(" ↔ event #%d (%s, ex %s, %s) has status 'proposto': confirm it (didi events confirm %d) so the base applies it%s", best.id, best.typ, best.ex, factor, best.id, differs))
		default:
			res.Reconciled = append(res.Reconciled, label+fmt.Sprintf(" ↔ confirmed event #%d (ex %s, %s), already applied by the base%s", best.id, best.ex, factor, differs))
		}
	}

	// Recorded incomes against the estimates they superseded.
	byMovement := map[int64]IncomeItem{}
	for _, it := range l.income {
		if it.Superseded && it.SupersededBy != nil {
			byMovement[*it.SupersededBy] = it
		}
	}
	var order []int64
	for id := range created {
		order = append(order, id)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	for _, id := range order {
		r := created[id]
		if r.n.Type != TypeIncomeReceived {
			continue
		}
		est, ok := byMovement[id]
		if !ok {
			res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: %s %s %s on %s has no estimate to replace: the base has no confirmed cash event for %s within %d days, or the book held no position on its com date — the amount counts as recorded", r.line, r.n.Note, r.n.CodNeg, r.n.Value, r.n.TradeDate, r.n.CodNeg, incomeMatchDays))
			continue
		}
		res.Reconciled = append(res.Reconciled, fmt.Sprintf("line %d: %s %s %s on %s replaces the estimate of event #%d (%s, %d × %s = %s)", r.line, r.n.Note, r.n.CodNeg, r.n.Value, r.n.TradeDate, *est.EventID, est.Type, est.Quantity, est.UnitValue, est.Net))
		if q, ok := mv.incomeQty[r.line]; ok && q != est.Quantity {
			res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: the extract paid %s on %d units of %s, the book held %d on the com date (%s): movements may be missing", r.line, r.n.Note, q, r.n.CodNeg, est.Quantity, est.ComDate))
		}
	}
	return ids, nil
}
