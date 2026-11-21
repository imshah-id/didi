// Package events is the corporate-events core of Didi (PRD-F6): documents
// from the CVM, the events extracted from them, proposals from the price
// detector, manual confirmation, and the adjusted-series computation.
//
// Invariants:
//   - the raw price series is never modified or persisted in adjusted form;
//   - events from a source are never edited in place: a correction creates a
//     new event and cancels the old one, with a pointer between them;
//   - only events with status "confirmado" take part in adjustments;
//   - every state change is written to event_changes.
package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// Event types.
const (
	TypeCash         = "provento_dinheiro" // cash, subtype unknown
	TypeDividend     = "dividendo"
	TypeJCP          = "jcp"
	TypeIncome       = "rendimento"
	TypeSplit        = "desdobramento"
	TypeReverseSplit = "grupamento"
	TypeBonus        = "bonificacao"
)

// Statuses.
const (
	StatusProposed  = "proposto"
	StatusConfirmed = "confirmado"
	StatusRejected  = "rejeitado"
	StatusCancelled = "cancelado"
)

// Sources.
const (
	SourceCVMIPE   = "cvm_ipe"
	SourceCVMFRE   = "cvm_fre"
	SourceDetector = "detector"
	SourceManual   = "manual"
)

// Document statuses.
const (
	DocListed      = "listed"
	DocImported    = "imported"
	DocPending     = "pending"
	DocSuperseded  = "superseded"
	DocUnavailable = "unavailable"
)

// ValueScale is the fixed scale of cash values (11 decimals, as the CVM form).
const ValueScale = 11

// IsCash reports whether the type is a cash distribution.
func IsCash(t string) bool {
	return t == TypeCash || t == TypeDividend || t == TypeJCP || t == TypeIncome
}

// IsStock reports whether the type changes the share count.
func IsStock(t string) bool {
	return t == TypeSplit || t == TypeReverseSplit || t == TypeBonus
}

// Event is one corporate event as stored.
type Event struct {
	ID            int64           `json:"id"`
	ISIN          string          `json:"isin"`
	Type          string          `json:"type"`
	ApprovalDate  civil.Date      `json:"approval_date"`
	ComDate       civil.Date      `json:"com_date"`
	ExDate        civil.Date      `json:"ex_date"`
	ExDateDerived bool            `json:"ex_date_derived"`
	PaymentDate   civil.Date      `json:"payment_date"`
	Value         *int64          `json:"-"`               // cash, scaled 1e11
	ValueText     string          `json:"value,omitempty"` // decimal string for clients
	Currency      string          `json:"currency"`
	FactorNum     *int64          `json:"factor_num,omitempty"` // stock events
	FactorDen     *int64          `json:"factor_den,omitempty"`
	Status        string          `json:"status"`
	Source        string          `json:"source"`
	DocumentID    *int64          `json:"document_id,omitempty"`
	LineNo        *int64          `json:"line_no,omitempty"`
	SupersedesID  *int64          `json:"supersedes_id,omitempty"`
	SupersededBy  *int64          `json:"superseded_by,omitempty"`
	Detail        json.RawMessage `json:"detail,omitempty"`
	// Evidence is what the data around a detector proposal show about it
	// (PRD-F13 §3.3); empty for every other event.
	Evidence  string `json:"evidence,omitempty"`
	Reason    string `json:"reason,omitempty"`
	CreatedAt string `json:"created_at"`
	Revision  *int64 `json:"revision,omitempty"`
}

// Factor returns the adjustment factor of the event as a rational
// (num/den) applied to prices BEFORE the ex date, and whether it is defined.
// For stock events: new quantity = old * FactorNum / FactorDen, so the price
// factor is FactorDen/FactorNum. Cash events need the com-date price and are
// handled by the adjuster.
func (e Event) stockPriceFactor() (num, den int64, ok bool) {
	if !IsStock(e.Type) || e.FactorNum == nil || e.FactorDen == nil || *e.FactorNum <= 0 || *e.FactorDen <= 0 {
		return 0, 0, false
	}
	return *e.FactorDen, *e.FactorNum, true
}

// Document is a source document row.
type Document struct {
	ID            int64      `json:"id"`
	Source        string     `json:"source"`
	Protocol      string     `json:"protocol"`
	Version       int        `json:"version"`
	Sequence      string     `json:"sequence,omitempty"`
	CNPJ          string     `json:"cnpj"`
	Company       string     `json:"company"`
	CVMCode       string     `json:"cvm_code,omitempty"`
	Category      string     `json:"category"`
	ReferenceDate civil.Date `json:"reference_date"`
	DeliveryDate  civil.Date `json:"delivery_date"`
	Presentation  string     `json:"presentation,omitempty"`
	Link          string     `json:"link"`
	SHA256        string     `json:"sha256,omitempty"`
	StoredPath    string     `json:"stored_path,omitempty"`
	Status        string     `json:"status"`
	Note          string     `json:"note,omitempty"`
	FetchedAt     string     `json:"fetched_at,omitempty"`
	ImportedAt    string     `json:"imported_at,omitempty"`
}

// Service is the events core bound to a store.
type Service struct {
	db *store.DB
}

// New binds the service.
func New(db *store.DB) *Service { return &Service{db: db} }

// FormatValue renders a scaled cash value as a decimal string.
func FormatValue(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	p := int64(math.Pow10(ValueScale))
	s := fmt.Sprintf("%d.%0*d", v/p, ValueScale, v%p)
	if neg {
		return "-" + s
	}
	return s
}

// ParseValue parses "0.08130019210" or "0,0813" into the fixed scale.
func ParseValue(s string) (int64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	if s == "" {
		return 0, fmt.Errorf("empty value")
	}
	intPart, frac, _ := strings.Cut(s, ".")
	if len(frac) > ValueScale {
		if strings.Trim(frac[ValueScale:], "0") != "" {
			return 0, fmt.Errorf("more than %d decimals", ValueScale)
		}
		frac = frac[:ValueScale]
	}
	frac += strings.Repeat("0", ValueScale-len(frac))
	var n int64
	if _, err := fmt.Sscanf(intPart+frac, "%d", &n); err != nil {
		return 0, fmt.Errorf("%q is not a decimal", s)
	}
	return n, nil
}

const eventCols = `e.id, e.isin, e.type, COALESCE(e.approval_date,''), COALESCE(e.com_date,''), COALESCE(e.ex_date,''), e.ex_date_derived,
	COALESCE(e.payment_date,''), e.value, e.currency, e.factor_num, e.factor_den, e.status, e.source, e.document_id, e.line_no,
	e.supersedes_id, e.superseded_by, COALESCE(e.detail_json,''), COALESCE(e.reason,''), e.created_at, e.revision`

func scanEvent(sc interface{ Scan(...any) error }) (Event, error) {
	var e Event
	var approval, com, ex, pay, detail string
	var derived int
	var value, fnum, fden, docID, lineNo, sup, supBy, rev sql.NullInt64
	err := sc.Scan(&e.ID, &e.ISIN, &e.Type, &approval, &com, &ex, &derived, &pay, &value, &e.Currency, &fnum, &fden,
		&e.Status, &e.Source, &docID, &lineNo, &sup, &supBy, &detail, &e.Reason, &e.CreatedAt, &rev)
	if err != nil {
		return e, err
	}
	e.ApprovalDate, _ = civil.Parse(approval)
	e.ComDate, _ = civil.Parse(com)
	e.ExDate, _ = civil.Parse(ex)
	e.PaymentDate, _ = civil.Parse(pay)
	e.ExDateDerived = derived == 1
	e.Value = nullInt(value)
	if e.Value != nil {
		e.ValueText = FormatValue(*e.Value)
	}
	e.FactorNum, e.FactorDen = nullInt(fnum), nullInt(fden)
	e.DocumentID, e.LineNo = nullInt(docID), nullInt(lineNo)
	e.SupersedesID, e.SupersededBy, e.Revision = nullInt(sup), nullInt(supBy), nullInt(rev)
	if detail != "" {
		e.Detail = json.RawMessage(detail)
		if e.Source == "detector" || e.Status == StatusProposed {
			var d struct {
				Evidence string `json:"evidence"`
			}
			if json.Unmarshal(e.Detail, &d) == nil {
				e.Evidence = d.Evidence
			}
		}
	}
	return e, nil
}

func nullInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func dateOrNil(d civil.Date) any {
	if d.IsZero() {
		return nil
	}
	return d.String()
}

func strOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// deriveExDate returns the first trading session in the base after the
// com date (any instrument), or zero when the base has none yet.
func deriveExDate(ctx context.Context, q store.Querier, com civil.Date) (civil.Date, error) {
	var next sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT MIN(trade_date) FROM observations WHERE trade_date > ?`, com.String()).Scan(&next); err != nil {
		return civil.Date{}, err
	}
	if !next.Valid {
		return civil.Date{}, nil
	}
	return civil.Parse(next.String)
}

// isinKnown reports whether any instrument in the base carries the ISIN.
func isinKnown(ctx context.Context, q store.Querier, isin string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM instruments WHERE codisi = ?`, isin).Scan(&n)
	return n > 0, err
}

// logChange appends to the audit trail.
func logChange(ctx context.Context, q store.Querier, eventID int64, action string, before, after any, reason string, revision *int64) error {
	var b, a []byte
	if before != nil {
		b, _ = json.Marshal(before)
	}
	if after != nil {
		a, _ = json.Marshal(after)
	}
	var rev any
	if revision != nil {
		rev = *revision
	}
	_, err := q.ExecContext(ctx, `INSERT INTO event_changes(event_id, action, before_json, after_json, reason, changed_at, revision)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, eventID, action, strOrNil(string(b)), strOrNil(string(a)), strOrNil(reason), store.Now(), rev)
	return err
}

// getEvent loads one event.
func getEvent(ctx context.Context, q store.Querier, id int64) (Event, error) {
	e, err := scanEvent(q.QueryRowContext(ctx, `SELECT `+eventCols+` FROM events e WHERE e.id = ?`, id))
	if err == sql.ErrNoRows {
		return e, fmt.Errorf("events: event #%d not found", id)
	}
	return e, err
}
