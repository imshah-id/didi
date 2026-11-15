package events

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/phbpx/didi/internal/pdftext"
	"github.com/phbpx/didi/internal/proventos"
	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// Fetcher downloads a document link to dst. found=false means the server
// has no PDF for it (persistently HTML, or 404).
type Fetcher interface {
	FetchDocument(ctx context.Context, link, dst string) (found bool, err error)
}

// ProcessOptions control ProcessDocuments.
type ProcessOptions struct {
	Fetcher Fetcher // nil = only import files already on disk
	Limit   int     // max documents handled in one run (0 = all)
	Log     io.Writer
	// RetryPending re-parses documents left pending (after a parser fix).
	RetryPending bool
}

// ProcessResult summarises a run.
type ProcessResult struct {
	Considered      int      `json:"considered"`
	Fetched         int      `json:"fetched"`
	Imported        int      `json:"imported"`
	Pending         int      `json:"pending"`
	Unavailable     int      `json:"unavailable"`
	Skipped         int      `json:"skipped"` // no file and no fetcher
	EventsCreated   int      `json:"events_created"`
	EventsCancelled int      `json:"events_cancelled"`
	EventsDuplicate int      `json:"events_duplicate"` // lines repeating an event imported from an earlier filing
	EventsRefiled   int      `json:"events_refiled"`   // events replaced by a refiling of the same act under a new protocol (PRD-F6 §6)
	Orphans         int      `json:"orphan_events"`    // ISIN not present in the quote base
	Revision        int64    `json:"revision"`
	Pendings        []string `json:"pendings,omitempty"`
}

// ProcessDocuments fetches (when a Fetcher is given) and imports every
// listed or previously unavailable document (RF-12).
func (s *Service) ProcessDocuments(ctx context.Context, o ProcessOptions) (*ProcessResult, error) {
	if o.Log == nil {
		o.Log = io.Discard
	}
	res := &ProcessResult{}
	statuses := "'listed', 'unavailable'"
	if o.RetryPending {
		statuses += ", 'pending'"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, protocol, version, link, status FROM event_documents
		WHERE source = 'cvm_ipe' AND status IN (`+statuses+`) ORDER BY delivery_date, protocol, version`)
	if err != nil {
		return nil, err
	}
	type todo struct {
		id       int64
		protocol string
		version  int
		link     string
	}
	var work []todo
	for rows.Next() {
		var t todo
		var st string
		if err := rows.Scan(&t.id, &t.protocol, &t.version, &t.link, &st); err != nil {
			rows.Close()
			return nil, err
		}
		work = append(work, t)
	}
	rows.Close()

	for _, t := range work {
		if o.Limit > 0 && res.Considered >= o.Limit {
			break
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		res.Considered++
		path := s.originalPath(fmt.Sprintf("%s-v%d.pdf", t.protocol, t.version))
		if _, err := os.Stat(path); err != nil {
			if o.Fetcher == nil {
				res.Skipped++
				continue
			}
			fmt.Fprintf(o.Log, "fetching %s v%d\n", t.protocol, t.version)
			found, err := o.Fetcher.FetchDocument(ctx, t.link, path)
			if err != nil {
				return res, err
			}
			if !found {
				res.Unavailable++
				if _, err := s.db.ExecContext(ctx, `UPDATE event_documents SET status = 'unavailable', fetched_at = ?, note = 'server returned no PDF' WHERE id = ?`, store.Now(), t.id); err != nil {
					return res, err
				}
				continue
			}
			res.Fetched++
			if _, err := s.db.ExecContext(ctx, `UPDATE event_documents SET fetched_at = ? WHERE id = ?`, store.Now(), t.id); err != nil {
				return res, err
			}
		}
		r, err := s.ImportDocumentFile(ctx, t.id, path)
		if err != nil {
			return res, fmt.Errorf("document %s v%d: %w", t.protocol, t.version, err)
		}
		if r.Pending {
			res.Pending++
			res.Pendings = append(res.Pendings, fmt.Sprintf("%s v%d: %s", t.protocol, t.version, r.Note))
			fmt.Fprintf(o.Log, "pending %s v%d: %s\n", t.protocol, t.version, r.Note)
		} else {
			res.Imported++
			res.EventsCreated += r.EventsCreated
			res.EventsCancelled += r.EventsCancelled
			res.EventsDuplicate += r.Duplicates
			res.EventsRefiled += r.Refiled
			res.Orphans += r.Orphans
		}
	}
	res.Revision, err = store.Revision(ctx, s.db)
	return res, err
}

// DocumentResult is the outcome of importing one document file.
type DocumentResult struct {
	Pending         bool
	Note            string
	EventsCreated   int
	EventsCancelled int
	Duplicates      int // lines already present from an earlier filing
	Refiled         int // events of another protocol replaced by this document's lines, or this document's lines born cancelled (PRD-F6 §6)
	Orphans         int
}

// ImportDocumentFile parses a Relatório de Proventos PDF and records its
// events as confirmed, or marks the document pending with the reasons. The
// whole import is one transaction.
func (s *Service) ImportDocumentFile(ctx context.Context, docID int64, path string) (*DocumentResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	sum, size, err := hashFile(path)
	if err != nil {
		return nil, err
	}

	var rep *proventos.Report
	var problems []string
	ext, err := pdftext.Extract(data)
	if err != nil {
		problems = append(problems, "pdf: "+err.Error())
	} else {
		rep, err = proventos.Parse(ext.Words)
		if err != nil {
			problems = append(problems, err.Error())
			if size <= 4096 {
				// Seen for 110 documents of 2022–2023: the CVM serves a
				// 2 KB PDF holding only the index page, consistently.
				problems = append(problems, fmt.Sprintf("file is a %d-byte stub: the CVM served only the index page", size))
			}
		} else {
			// The first forms of 2022 often left "Denominação Social" blank;
			// the IPE index that listed the document names the company.
			if rep.Company == "" {
				var indexed string
				if err := s.db.QueryRowContext(ctx, `SELECT company FROM event_documents WHERE id = ?`, docID).Scan(&indexed); err != nil && !errors.Is(err, sql.ErrNoRows) {
					return nil, err
				}
				rep.AdoptCompany(indexed)
			}
			problems = append(problems, rep.Problems...)
			if len(ext.Warnings) > 0 && len(rep.Problems) > 0 {
				problems = append(problems, "pdf warnings: "+strings.Join(ext.Warnings, "; "))
			}
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var parsedJSON any
	if rep != nil {
		b, _ := json.Marshal(rep)
		parsedJSON = string(b)
	}
	res := &DocumentResult{}
	if len(problems) > 0 {
		res.Pending = true
		res.Note = strings.Join(problems, "; ")
		if _, err := tx.ExecContext(ctx, `UPDATE event_documents SET status = 'pending', note = ?, sha256 = ?, stored_path = ?, size_bytes = ?, parsed_json = ? WHERE id = ?`,
			res.Note, sum, path, size, parsedJSON, docID); err != nil {
			return nil, err
		}
		return res, tx.Commit()
	}

	var doc Document
	if err := tx.QueryRowContext(ctx, `SELECT protocol, version, company FROM event_documents WHERE id = ?`, docID).Scan(&doc.Protocol, &doc.Version, &doc.Company); err != nil {
		return nil, err
	}

	// Cross-check the report against the index entry.
	if rep.Protocol != "" && rep.Protocol != doc.Protocol {
		// The form's "Protocolo Provento" is the protocol of the proventos
		// filing itself, which differs from the IPE delivery protocol in the
		// index; record both, do not fail.
	}

	// Events (RF-12): one per ISIN line, confirmed, subtype only when the
	// linked document text is unequivocal.
	typ := inferType(rep.LinkedDocText + " " + rep.CorporateAct)
	exDate, err := deriveExDate(ctx, tx, rep.LastDateWith)
	if err != nil {
		return nil, err
	}
	var newIDs []int64
	for i, ln := range rep.Lines {
		// Companies re-file the form whenever the payment schedule changes,
		// repeating events already imported from an earlier protocol. Same
		// ISIN, com date and gross value from another document is the same
		// event (PRD-F6 §6): count it, keep the first one, link the document.
		var dup int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM events WHERE isin = ? AND com_date = ? AND value = ? AND status = 'confirmado'
			AND document_id IS NOT NULL AND document_id <> ? ORDER BY id LIMIT 1`,
			ln.ISIN, dateOrNil(rep.LastDateWith), ln.GrossValue, docID).Scan(&dup)
		if err == nil {
			res.Duplicates++
			if err := logChange(ctx, tx, dup, "duplicate_filing", nil, map[string]any{"document_id": docID, "line_no": i + 1, "payment_date": dateOrNil(ln.PaymentDate)}, "same ISIN, com date and value in a later filing", nil); err != nil {
				return nil, err
			}
			continue
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		known, err := isinKnown(ctx, tx, ln.ISIN)
		if err != nil {
			return nil, err
		}
		if !known {
			res.Orphans++
		}
		detail := map[string]any{
			"company": rep.Company, "base_period": ln.BasePeriod, "fiscal_year": ln.FiscalYear, "updated": ln.Updated,
			"payment_form": ln.PaymentForm, "gross_text": ln.GrossText, "linked_doc_code": rep.LinkedDocCode,
			"linked_doc_text": rep.LinkedDocText, "corporate_act": rep.CorporateAct, "form_protocol": rep.Protocol,
			"orphan": !known,
		}
		if len(rep.Installments) > 0 {
			detail["installments"] = rep.Installments
		}
		db, _ := json.Marshal(detail)
		value := ln.GrossValue
		out, err := tx.ExecContext(ctx, `INSERT INTO events(isin, type, approval_date, com_date, ex_date, ex_date_derived, payment_date, value, currency,
				status, source, document_id, line_no, detail_json, created_at, revision)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'R$', 'confirmado', 'cvm_ipe', ?, ?, ?, ?, NULL)`,
			ln.ISIN, typ, dateOrNil(rep.ApprovalDate), dateOrNil(rep.LastDateWith), dateOrNil(exDate), boolInt(!exDate.IsZero()),
			dateOrNil(ln.PaymentDate), value, docID, i+1, string(db), store.Now())
		if err != nil {
			return nil, fmt.Errorf("events: insert line %d: %w", i+1, err)
		}
		id, _ := out.LastInsertId()
		newIDs = append(newIDs, id)
		res.EventsCreated++
	}

	// Supersede older imported versions of the same protocol (RF-13).
	cancelled, err := s.supersedeOlder(ctx, tx, docID, doc.Protocol, doc.Version, newIDs, rep)
	if err != nil {
		return nil, err
	}
	res.EventsCancelled = cancelled

	// The same act refiled under another protocol (PRD-F6 §6): the highest
	// form version wins, line by line, whichever order the filings arrive.
	var keys []refileKey
	for _, ln := range rep.Lines {
		keys = append(keys, refileKey{isin: ln.ISIN, approval: dateKey(rep.ApprovalDate), com: dateKey(rep.LastDateWith)})
	}
	outcome, err := resolveRefilings(ctx, tx, keys, true)
	if err != nil {
		return nil, err
	}
	refiled := outcome.cancelled
	res.Refiled = len(refiled)

	rev, err := store.Revision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if res.EventsCreated > 0 || cancelled > 0 || len(refiled) > 0 {
		if rev, err = store.BumpRevision(ctx, tx); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE events SET revision = ? WHERE document_id = ?`, rev, docID); err != nil {
			return nil, err
		}
		if len(refiled) > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE events SET revision = ? WHERE id IN (`+placeholders(len(refiled))+`)`,
				append([]any{rev}, idsToAny(refiled)...)...); err != nil {
				return nil, err
			}
		}
	}
	for _, id := range newIDs {
		if err := logChange(ctx, tx, id, "created", nil, map[string]any{"source": "cvm_ipe", "document_id": docID}, "", &rev); err != nil {
			return nil, err
		}
	}
	var note any
	switch {
	case res.Duplicates > 0 && res.Refiled > 0:
		note = fmt.Sprintf("%d of %d line(s) repeat events already imported from an earlier filing; %d event(s) replaced as a refiling of the same act", res.Duplicates, len(rep.Lines), res.Refiled)
	case res.Duplicates > 0:
		note = fmt.Sprintf("%d of %d line(s) repeat events already imported from an earlier filing", res.Duplicates, len(rep.Lines))
	case res.Refiled > 0:
		note = fmt.Sprintf("%d event(s) replaced as a refiling of the same act under another protocol", res.Refiled)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE event_documents SET status = 'imported', note = ?, sha256 = ?, stored_path = ?, size_bytes = ?, parsed_json = ?, imported_at = ? WHERE id = ?`,
		note, sum, path, size, parsedJSON, store.Now(), docID); err != nil {
		return nil, err
	}
	return res, tx.Commit()
}

// supersedeOlder cancels the confirmed events of older imported versions of
// the same protocol, pointing each to the new event with the same ISIN when
// there is one, and marks those documents superseded.
func (s *Service) supersedeOlder(ctx context.Context, tx *sql.Tx, docID int64, protocol string, version int, newIDs []int64, rep *proventos.Report) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM event_documents WHERE source = 'cvm_ipe' AND protocol = ? AND version < ? AND status = 'imported'`, protocol, version)
	if err != nil {
		return 0, err
	}
	var olds []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		olds = append(olds, id)
	}
	rows.Close()
	if len(olds) == 0 {
		return 0, nil
	}
	byISIN := map[string]int64{}
	for i, ln := range rep.Lines {
		if i < len(newIDs) {
			if _, seen := byISIN[ln.ISIN]; !seen {
				byISIN[ln.ISIN] = newIDs[i]
			}
		}
	}
	cancelled := 0
	for _, old := range olds {
		evs, err := tx.QueryContext(ctx, `SELECT id, isin FROM events WHERE document_id = ? AND status = 'confirmado'`, old)
		if err != nil {
			return 0, err
		}
		type ev struct {
			id   int64
			isin string
		}
		var list []ev
		for evs.Next() {
			var e ev
			if err := evs.Scan(&e.id, &e.isin); err != nil {
				evs.Close()
				return 0, err
			}
			list = append(list, e)
		}
		evs.Close()
		for _, e := range list {
			var succ any
			if id, ok := byISIN[e.isin]; ok {
				succ = id
				if _, err := tx.ExecContext(ctx, `UPDATE events SET supersedes_id = ? WHERE id = ? AND supersedes_id IS NULL`, e.id, id); err != nil {
					return 0, err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE events SET status = 'cancelado', superseded_by = ?, reason = ? WHERE id = ?`,
				succ, fmt.Sprintf("superseded by protocol %s version %d", protocol, version), e.id); err != nil {
				return 0, err
			}
			if err := logChange(ctx, tx, e.id, "superseded", map[string]any{"status": "confirmado"}, map[string]any{"status": "cancelado", "superseded_by": succ}, "reapresentação", nil); err != nil {
				return 0, err
			}
			cancelled++
		}
		if _, err := tx.ExecContext(ctx, `UPDATE event_documents SET status = 'superseded', note = ? WHERE id = ?`,
			fmt.Sprintf("superseded by version %d (document #%d)", version, docID), old); err != nil {
			return 0, err
		}
	}
	return cancelled, nil
}

// dateKey renders a date as the events table stores it ("" when unknown).
func dateKey(d civil.Date) string {
	if d.IsZero() {
		return ""
	}
	return d.String()
}

// inferType returns the cash subtype only when the linked document's text
// names exactly one kind; otherwise the generic cash type (PRD-F6 §2).
func inferType(text string) string {
	t := strings.ToLower(text)
	div := strings.Contains(t, "dividendo")
	jcp := strings.Contains(t, "juros sobre") || strings.Contains(t, "jcp") || strings.Contains(t, "juros s/")
	rend := strings.Contains(t, "rendimento")
	switch {
	case div && !jcp && !rend:
		return TypeDividend
	case jcp && !div && !rend:
		return TypeJCP
	case rend && !div && !jcp:
		return TypeIncome
	default:
		return TypeCash
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// RefreshExDates fills ex_date for events whose com date now has a later
// trading session in the base (e.g. after new quotes were imported).
func (s *Service) RefreshExDates(ctx context.Context) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, com_date FROM events WHERE ex_date IS NULL AND com_date IS NOT NULL AND status IN ('confirmado', 'proposto')`)
	if err != nil {
		return 0, err
	}
	type pending struct {
		id  int64
		com string
	}
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.com); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, p)
	}
	rows.Close()
	n := 0
	for _, p := range list {
		com, err := civil.Parse(p.com)
		if err != nil {
			continue
		}
		ex, err := deriveExDate(ctx, s.db, com)
		if err != nil {
			return n, err
		}
		if ex.IsZero() {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `UPDATE events SET ex_date = ?, ex_date_derived = 1 WHERE id = ? AND ex_date IS NULL`, ex.String(), p.id); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

var errNoDocument = errors.New("events: document not found")

// Documents lists source documents, optionally by status.
func (s *Service) Documents(ctx context.Context, status string, limit int) ([]Document, error) {
	if limit <= 0 {
		limit = 100
	}
	where := "1=1"
	var args []any
	if status != "" {
		where = "status = ?"
		args = append(args, status)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, source, protocol, version, COALESCE(sequence,''), cnpj, company, COALESCE(cvm_code,''), category,
			COALESCE(reference_date,''), COALESCE(delivery_date,''), COALESCE(presentation,''), link, COALESCE(sha256,''), COALESCE(stored_path,''),
			status, COALESCE(note,''), COALESCE(fetched_at,''), COALESCE(imported_at,'')
		FROM event_documents WHERE `+where+` ORDER BY delivery_date DESC, id DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		var d Document
		var ref, del string
		if err := rows.Scan(&d.ID, &d.Source, &d.Protocol, &d.Version, &d.Sequence, &d.CNPJ, &d.Company, &d.CVMCode, &d.Category,
			&ref, &del, &d.Presentation, &d.Link, &d.SHA256, &d.StoredPath, &d.Status, &d.Note, &d.FetchedAt, &d.ImportedAt); err != nil {
			return nil, err
		}
		d.ReferenceDate, _ = civil.Parse(ref)
		d.DeliveryDate, _ = civil.Parse(del)
		out = append(out, d)
	}
	return out, rows.Err()
}

// originalsDir ensures the cvm originals directory exists.
func (s *Service) originalsDir() (string, error) {
	dir := filepath.Dir(s.originalPath("x"))
	return dir, os.MkdirAll(dir, 0o755)
}
