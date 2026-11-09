// Package portfolio is the portfolio core of Didi (PRD-F11, ADR-0002): a
// ledger of movements recorded by the person, and positions, average cost,
// cash and statements derived from it on demand, using the prices and the
// confirmed corporate events already in the base.
//
// Invariants:
//   - movements are the only persisted facts; everything else is recomputed;
//   - a movement is never edited: it is cancelled (with a reason) and a new
//     one is recorded; every change goes to movement_changes;
//   - only events with status "confirmado" are applied to positions;
//   - nothing is estimated silently: implicit deposits, estimated income and
//     missing fees are declared in the response.
package portfolio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

// Movement types (PRD-F11 §3.2).
const (
	TypeBuy            = "compra"
	TypeSell           = "venda"
	TypeSubscription   = "subscricao"
	TypeTransferIn     = "transferencia_entrada"
	TypeTransferOut    = "transferencia_saida"
	TypeFractionSale   = "venda_fracao"
	TypeIncomeReceived = "provento_recebido"
	TypeDeposit        = "aporte"
	TypeWithdrawal     = "retirada"
)

// Statuses and sources.
const (
	StatusActive    = "ativo"
	StatusCancelled = "cancelado"

	SourceManual = "manual"
	SourceCSV    = "csv"
	SourceB3     = "b3_extrato" // trading extract of the B3 investor area

	// DefaultPortfolio is created on first use and assumed when no name is given.
	DefaultPortfolio = "principal"
)

var allTypes = []string{TypeBuy, TypeSell, TypeSubscription, TypeTransferIn, TypeTransferOut, TypeFractionSale, TypeIncomeReceived, TypeDeposit, TypeWithdrawal}

// hasInstrument reports whether the type refers to an ISIN.
func hasInstrument(t string) bool { return t != TypeDeposit && t != TypeWithdrawal }

// hasQuantity reports whether the type moves units.
func hasQuantity(t string) bool {
	return t == TypeBuy || t == TypeSell || t == TypeSubscription || t == TypeTransferIn || t == TypeTransferOut
}

// hasPrice reports whether the type carries a unit price.
func hasPrice(t string) bool { return t == TypeBuy || t == TypeSell || t == TypeSubscription }

// hasValue reports whether the type carries a cash amount (or a cost).
func hasValue(t string) bool {
	return t == TypeTransferIn || t == TypeFractionSale || t == TypeIncomeReceived || t == TypeDeposit || t == TypeWithdrawal
}

var isinRe = regexp.MustCompile(`^BR[A-Z0-9]{10}$`)

// Portfolio is a named book of movements.
type Portfolio struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Currency    string `json:"currency"`
	CreatedAt   string `json:"created_at"`
	Movements   int    `json:"movements"` // active
	FirstDate   string `json:"first_date,omitempty"`
	LastDate    string `json:"last_date,omitempty"`
}

// Movement is one recorded fact.
type Movement struct {
	ID          int64      `json:"id"`
	PortfolioID int64      `json:"portfolio_id"`
	Type        string     `json:"type"`
	TradeDate   civil.Date `json:"trade_date"`
	ISIN        string     `json:"isin,omitempty"`
	CodNeg      string     `json:"codneg,omitempty"`
	Quantity    *int64     `json:"quantity,omitempty"`
	Price       *dec.Cents `json:"price,omitempty"`
	Fees        dec.Cents  `json:"fees"`
	Value       *dec.Cents `json:"value,omitempty"`
	EventID     *int64     `json:"event_id,omitempty"`
	Account     string     `json:"account,omitempty"`
	Note        string     `json:"note,omitempty"`
	Source      string     `json:"source"`
	ImportID    *int64     `json:"import_id,omitempty"`
	LineNo      *int64     `json:"line_no,omitempty"`
	Status      string     `json:"status"`
	Reason      string     `json:"reason,omitempty"`
	CreatedAt   string     `json:"created_at"`
	CancelledAt string     `json:"cancelled_at,omitempty"`
	Revision    *int64     `json:"revision,omitempty"`
}

// NewMovement describes a movement to record. Either ISIN or CodNeg
// identifies the instrument; CodNeg is resolved to the ISIN it carried in
// the base on the trade date.
type NewMovement struct {
	Portfolio string // name; default DefaultPortfolio
	Type      string
	TradeDate civil.Date
	ISIN      string
	CodNeg    string
	Quantity  int64
	Price     dec.Cents
	Fees      dec.Cents
	Value     dec.Cents
	EventID   int64
	Account   string
	Note      string
	Reason    string // optional; goes to the audit trail
}

// Service is the portfolio core bound to a store.
type Service struct {
	db *store.DB
}

// New binds the service.
func New(db *store.DB) *Service { return &Service{db: db} }

// Notes declared with every derived answer (ADR-0002).
var Notes = []string{
	"Positions, average cost, cash and results are DERIVED on demand from the movements the person recorded and from events with status 'confirmado'; nothing here is persisted. They change when movements or events change (see 'revision').",
	"Average cost is the portfolio's own weighted average including the fees that were informed; fees are never estimated. It equals the tax (Receita Federal) average only when this portfolio holds every position of the same CPF across all brokers.",
	"Cash is implicit: sales and income credit it, purchases debit it, and a purchase without balance records an IMPLICIT deposit of the shortfall on the same date (flows marked implicit=true). Cash earns 0%. Explicit 'aporte'/'retirada' movements give the faithful picture.",
	"Income is ESTIMATED from confirmed cash events × position on the com date, credited on the payment date (or the ex date when the event has none): dividends and FII income gross; JCP net of the withholding rate in force on the payment date (15% to 2025-12-31, 17.5% from 2026-01-01). A recorded 'provento_recebido' replaces the estimate of the same ISIN credited within 7 days whose amount is closest to it (one for one).",
	"Stock events (split, reverse split, bonus) are applied on the ex date; the fractional remainder stays pending until a 'venda_fracao' records the auction proceeds. A bonus without a declared unit value adds zero cost (conservative: lower average, higher realized gain).",
	"Didi does not assess tax; this is not a tax computation (ADR-0002).",
}

// validate checks a movement in isolation (position-dependent checks happen in the replay).
func (n *NewMovement) validate() error {
	n.Type = strings.ToLower(strings.TrimSpace(n.Type))
	known := false
	for _, t := range allTypes {
		if t == n.Type {
			known = true
		}
	}
	if !known {
		return fmt.Errorf("portfolio: unknown movement type %q (accepted: %s)", n.Type, strings.Join(allTypes, ", "))
	}
	if n.TradeDate.IsZero() {
		return errors.New("portfolio: trade date is required")
	}
	if n.TradeDate.After(civil.Today()) {
		return fmt.Errorf("portfolio: trade date %s is in the future", n.TradeDate)
	}
	if n.Fees < 0 {
		return errors.New("portfolio: fees cannot be negative")
	}
	n.ISIN = strings.ToUpper(strings.TrimSpace(n.ISIN))
	n.CodNeg = strings.ToUpper(strings.TrimSpace(n.CodNeg))
	if hasInstrument(n.Type) {
		if n.ISIN == "" && n.CodNeg == "" {
			return fmt.Errorf("portfolio: %s needs a ticker or an ISIN", n.Type)
		}
		if n.ISIN != "" && !isinRe.MatchString(n.ISIN) {
			return fmt.Errorf("portfolio: invalid ISIN %q", n.ISIN)
		}
	} else if n.ISIN != "" || n.CodNeg != "" {
		return fmt.Errorf("portfolio: %s takes no instrument", n.Type)
	}
	if hasQuantity(n.Type) {
		if n.Quantity <= 0 {
			return fmt.Errorf("portfolio: %s needs a positive whole quantity", n.Type)
		}
	} else if n.Quantity != 0 {
		return fmt.Errorf("portfolio: %s takes no quantity", n.Type)
	}
	if hasPrice(n.Type) {
		if n.Price <= 0 {
			return fmt.Errorf("portfolio: %s needs a positive unit price", n.Type)
		}
	} else if n.Price != 0 {
		return fmt.Errorf("portfolio: %s takes no price (use value)", n.Type)
	}
	if hasValue(n.Type) {
		if n.Value <= 0 && n.Type != TypeTransferIn {
			return fmt.Errorf("portfolio: %s needs a positive value", n.Type)
		}
		if n.Value < 0 {
			return fmt.Errorf("portfolio: %s needs a non-negative cost in value", n.Type)
		}
	} else if n.Value != 0 {
		return fmt.Errorf("portfolio: %s takes no value (it is quantity × price ± fees)", n.Type)
	}
	if n.Type == TypeFractionSale && n.EventID <= 0 {
		return errors.New("portfolio: venda_fracao needs the id of the stock event that produced the fraction")
	}
	if n.Type != TypeFractionSale && n.EventID != 0 {
		return fmt.Errorf("portfolio: %s takes no event id", n.Type)
	}
	if !hasQuantity(n.Type) && !hasPrice(n.Type) && n.Fees != 0 {
		return fmt.Errorf("portfolio: %s takes no fees", n.Type)
	}
	return nil
}

// resolveInstrument fills the ISIN from the ticker (as traded on the date)
// or checks that a given ISIN exists in the base.
func resolveInstrument(ctx context.Context, q store.Querier, n *NewMovement) error {
	if !hasInstrument(n.Type) {
		return nil
	}
	if n.ISIN != "" {
		var c int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM instruments WHERE codisi = ?`, n.ISIN).Scan(&c); err != nil {
			return err
		}
		if c == 0 {
			return fmt.Errorf("portfolio: ISIN %s not in the base", n.ISIN)
		}
		return nil
	}
	isin, err := resolveISINAt(ctx, q, n.CodNeg, n.TradeDate)
	if err != nil {
		return err
	}
	n.ISIN = isin
	return nil
}

// resolveISINAt maps a ticker to the ISIN it carried on the date. The
// fractional-market suffix (PETR4F) is dropped when the base has no such
// ticker: the base holds only the round-lot market and the position is by
// ISIN anyway.
func resolveISINAt(ctx context.Context, q store.Querier, codneg string, on civil.Date) (string, error) {
	type cand struct{ isin, first, last string }
	load := func(cn string) ([]cand, error) {
		rows, err := q.QueryContext(ctx, `SELECT codisi, MIN(COALESCE(first_date,'')), MAX(COALESCE(last_date,'')) FROM instruments WHERE codneg = ? AND codisi <> '' GROUP BY codisi`, cn)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []cand
		for rows.Next() {
			var c cand
			if err := rows.Scan(&c.isin, &c.first, &c.last); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, rows.Err()
	}
	cands, err := load(codneg)
	if err != nil {
		return "", err
	}
	if len(cands) == 0 && len(codneg) >= 6 && strings.HasSuffix(codneg, "F") {
		if cands, err = load(strings.TrimSuffix(codneg, "F")); err != nil {
			return "", err
		}
	}
	switch len(cands) {
	case 0:
		return "", fmt.Errorf("portfolio: ticker %s not in the base (pass --isin)", codneg)
	case 1:
		return cands[0].isin, nil
	}
	var inRange []cand
	d := on.String()
	for _, c := range cands {
		if (c.first == "" || c.first <= d) && (c.last == "" || c.last >= d) {
			inRange = append(inRange, c)
		}
	}
	if len(inRange) == 1 {
		return inRange[0].isin, nil
	}
	var isins []string
	for _, c := range cands {
		isins = append(isins, c.isin)
	}
	return "", fmt.Errorf("portfolio: ticker %s maps to several ISINs (%s) around %s; pass --isin", codneg, strings.Join(isins, ", "), on)
}

// currentTicker returns the ticker most recently seen for the ISIN.
func currentTicker(ctx context.Context, q store.Querier, isin string) string {
	var cn string
	_ = q.QueryRowContext(ctx, `SELECT codneg FROM instruments WHERE codisi = ? ORDER BY last_date DESC, obs_count DESC LIMIT 1`, isin).Scan(&cn)
	return cn
}

const movementCols = `m.id, m.portfolio_id, m.type, m.trade_date, COALESCE(m.isin,''), COALESCE(m.codneg,''), m.quantity, m.price, m.fees, m.value,
	m.event_id, m.account, m.note, m.source, m.import_id, m.line_no, m.status, COALESCE(m.reason,''), m.created_at, COALESCE(m.cancelled_at,''), m.revision`

func scanMovement(sc interface{ Scan(...any) error }) (Movement, error) {
	var m Movement
	var date string
	var qty, price, value, eventID, importID, lineNo, rev sql.NullInt64
	var fees int64
	err := sc.Scan(&m.ID, &m.PortfolioID, &m.Type, &date, &m.ISIN, &m.CodNeg, &qty, &price, &fees, &value,
		&eventID, &m.Account, &m.Note, &m.Source, &importID, &lineNo, &m.Status, &m.Reason, &m.CreatedAt, &m.CancelledAt, &rev)
	if err != nil {
		return m, err
	}
	m.TradeDate, _ = civil.Parse(date)
	m.Fees = dec.Cents(fees)
	if qty.Valid {
		v := qty.Int64
		m.Quantity = &v
	}
	if price.Valid {
		v := dec.Cents(price.Int64)
		m.Price = &v
	}
	if value.Valid {
		v := dec.Cents(value.Int64)
		m.Value = &v
	}
	m.EventID, m.ImportID, m.LineNo, m.Revision = nullInt(eventID), nullInt(importID), nullInt(lineNo), nullInt(rev)
	return m, nil
}

func nullInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func nilIfZero(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func strOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// logChange appends to the audit trail.
func logChange(ctx context.Context, q store.Querier, movementID int64, action string, before, after any, reason string, revision int64) error {
	var b, a []byte
	if before != nil {
		b, _ = json.Marshal(before)
	}
	if after != nil {
		a, _ = json.Marshal(after)
	}
	_, err := q.ExecContext(ctx, `INSERT INTO movement_changes(movement_id, action, before_json, after_json, reason, changed_at, revision)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, movementID, action, strOrNil(string(b)), strOrNil(string(a)), strOrNil(reason), store.Now(), revision)
	return err
}

func getMovement(ctx context.Context, q store.Querier, id int64) (Movement, error) {
	m, err := scanMovement(q.QueryRowContext(ctx, `SELECT `+movementCols+` FROM movements m WHERE m.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, fmt.Errorf("portfolio: movement #%d not found", id)
	}
	return m, err
}
