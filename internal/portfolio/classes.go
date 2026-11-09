package portfolio

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/phbpx/didi/internal/store"
	"github.com/phbpx/didi/internal/types/civil"
)

// Asset classes (PRD-F11 §10.1). The class is an input for the person's own
// tax work (the exemption by monthly volume applies to shares only); Didi
// never assesses tax (ADR-0002 D3).
const (
	ClassAcao    = "acao"
	ClassUnit    = "unit"
	ClassBDR     = "bdr"
	ClassFII     = "fii"
	ClassFiagro  = "fiagro"
	ClassETF     = "etf"
	ClassCota    = "cota" // quota whose kind the base cannot tell (BDI 14 since 2025-10-28)
	ClassDireito = "direito"
	ClassRecibo  = "recibo"
	ClassBonus   = "bonus"
	ClassUnknown = "desconhecida"
)

// AllClasses lists the accepted classes, in display order.
var AllClasses = []string{ClassAcao, ClassUnit, ClassBDR, ClassFII, ClassFiagro, ClassETF, ClassCota, ClassDireito, ClassRecibo, ClassBonus, ClassUnknown}

// Sources of a class.
const (
	ClassSourceRule     = "rule"     // derived from the especi/codbdi history of the ISIN
	ClassSourceOverride = "override" // fixed by the person (asset_classes)
)

// bdi14Reclass is the day the B3 started moving FIIs and Fiagros into BDI 14,
// next to the ETFs; from then on a quota first seen in 14 is indeterminate.
var bdi14Reclass = civil.Of(2025, 10, 28)

// AssetClass is the class of an ISIN with how it was decided.
type AssetClass struct {
	ISIN    string   `json:"isin"`
	CodNeg  string   `json:"codneg,omitempty"`
	Class   string   `json:"class"`
	Source  string   `json:"source"`           // rule | override
	Rule    string   `json:"rule,omitempty"`   // the rule that fired, in words
	Tokens  []string `json:"tokens,omitempty"` // first token of each especi seen
	BDIs    []string `json:"bdis,omitempty"`   // codbdi seen, in order of first observation
	Note    string   `json:"note,omitempty"`   // the person's note on an override
	Warning string   `json:"warning,omitempty"`
	// RuleClass is what the rule says when an override is in force (so the
	// person can see what they overrode).
	RuleClass string `json:"rule_class,omitempty"`
}

// ClassesResult answers Classes: every ISIN that appears in the book.
type ClassesResult struct {
	Revision  int64        `json:"revision"`
	Portfolio Portfolio    `json:"portfolio"`
	Classes   []AssetClass `json:"classes"`
	Warnings  []string     `json:"warnings"`
	Notes     []string     `json:"notes"`
}

// ClassNotes explain the table.
var ClassNotes = []string{
	"The class comes from the first token of the instrument's 'especi' (ON/PN → acao, UNT → unit, DRN/DRE/DR1-3 → bdr, CI → quota, DIR → direito, BNS → bonus) and, for quotas, from the history of BDIs the ISIN went through: 12 → fii, else 13 → fiagro, else 14 before 2025-10-28 → etf, else 14 → cota (indeterminate). BDI 10 forces direito/recibo. Anything else is 'desconhecida'. The table is fixed in code (PRD-F11 §10.1) and was reconfirmed against the base on 2026-11-09.",
	"'cota' means the base cannot tell FII, Fiagro and ETF apart: since 2025-10-28 the B3 lists them side by side in BDI 14. Fix it with 'didi portfolio class TICKER fii|fiagro|etf' (source=override).",
	"'etf' does not separate fixed-income ETFs from equity ETFs; their tax treatment differs and the base has no way to know.",
	"Classes are an input for the person's own tax work; Didi does not assess tax (ADR-0002).",
}

var validClass = func() map[string]bool {
	m := map[string]bool{}
	for _, c := range AllClasses {
		m[c] = true
	}
	return m
}()

// instrumentRow is one (codbdi, especi) the ISIN went through.
type instrumentRow struct {
	codbdi, especi, codneg string
	first                  civil.Date
}

// especiToken normalises an especi to its type token: trim, cut at '*', first word.
func especiToken(especi string) string {
	s := strings.TrimSpace(especi)
	if i := strings.IndexByte(s, '*'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, ' '); i >= 0 {
		s = s[:i]
	}
	return strings.ToUpper(s)
}

// tokenClass maps a type token to a class, or "" for CI (needs the BDI history).
func tokenClass(tok string) string {
	switch tok {
	case "ON", "PN", "PNA", "PNB", "PNC", "PND", "PNE", "PNF":
		return ClassAcao
	case "UNT":
		return ClassUnit
	case "DRN", "DRE", "DR1", "DR2", "DR3":
		return ClassBDR
	case "DIR":
		return ClassDireito
	case "BNS":
		return ClassBonus
	case "CI":
		return ""
	}
	return ClassUnknown
}

// classifyRows applies the §10.1 table to the instrument history of one ISIN.
func classifyRows(isin string, rows []instrumentRow) AssetClass {
	ac := AssetClass{ISIN: isin, Source: ClassSourceRule}
	if len(rows) == 0 {
		ac.Class, ac.Rule = ClassUnknown, "ISIN not in the instruments table"
		return ac
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].first.Before(rows[j].first) })
	seenTok, seenBDI := map[string]bool{}, map[string]bool{}
	var tokens, bdis []string
	ac.CodNeg = rows[len(rows)-1].codneg // the most recently listed ticker
	for _, r := range rows {
		if t := especiToken(r.especi); !seenTok[t] {
			seenTok[t] = true
			tokens = append(tokens, t)
		}
		if !seenBDI[r.codbdi] {
			seenBDI[r.codbdi] = true
			bdis = append(bdis, r.codbdi)
		}
	}
	ac.Tokens, ac.BDIs = tokens, bdis

	// BDI 10 (rights and receipts) decides by itself.
	if seenBDI["10"] {
		if seenTok["DIR"] {
			ac.Class, ac.Rule = ClassDireito, "BDI 10 with token DIR"
		} else {
			ac.Class, ac.Rule = ClassRecibo, "BDI 10 with a non-DIR token (subscription receipt)"
		}
		return ac
	}
	classes := map[string]bool{}
	var rule string
	for _, t := range tokens {
		c := tokenClass(t)
		if c == "" {
			c, rule = quotaClass(rows, seenBDI)
		} else {
			rule = fmt.Sprintf("token %s", t)
		}
		classes[c] = true
	}
	if len(classes) > 1 {
		var list []string
		for c := range classes {
			list = append(list, c)
		}
		sort.Strings(list)
		ac.Class, ac.Rule = ClassUnknown, "tokens disagree: "+strings.Join(list, ", ")
		ac.Warning = fmt.Sprintf("%s (%s) matches more than one class (%s); fix it with 'didi portfolio class'", ac.CodNeg, isin, strings.Join(list, ", "))
		return ac
	}
	for c := range classes {
		ac.Class = c
	}
	ac.Rule = rule
	switch ac.Class {
	case ClassCota:
		ac.Warning = fmt.Sprintf("%s (%s): quota first seen in BDI 14 on or after %s; the base cannot tell FII, Fiagro and ETF apart — fix it with 'didi portfolio class %s fii|fiagro|etf'", ac.CodNeg, isin, bdi14Reclass, ac.CodNeg)
	case ClassETF:
		ac.Warning = fmt.Sprintf("%s (%s): etf — fixed-income ETFs are not distinguishable in the base and have their own tax treatment", ac.CodNeg, isin)
	case ClassUnknown:
		if ac.Warning == "" {
			ac.Warning = fmt.Sprintf("%s (%s): class unknown (%s); fix it with 'didi portfolio class'", ac.CodNeg, isin, ac.Rule)
		}
	}
	return ac
}

// quotaClass resolves a CI by the BDI history with precedence 12 > 13 > 14.
func quotaClass(rows []instrumentRow, seen map[string]bool) (string, string) {
	switch {
	case seen["12"]:
		return ClassFII, "CI seen in BDI 12 (precedence 12 > 13 > 14)"
	case seen["13"]:
		return ClassFiagro, "CI seen in BDI 13, never in 12"
	case seen["14"]:
		var first civil.Date
		for _, r := range rows {
			if r.codbdi == "14" && !r.first.IsZero() && (first.IsZero() || r.first.Before(first)) {
				first = r.first
			}
		}
		if !first.IsZero() && first.Before(bdi14Reclass) {
			return ClassETF, fmt.Sprintf("CI first seen in BDI 14 on %s, before the %s reclassification", first, bdi14Reclass)
		}
		return ClassCota, fmt.Sprintf("CI first seen in BDI 14 on %s, after the %s reclassification: indeterminate", first, bdi14Reclass)
	}
	return ClassUnknown, "CI only in BDI 05/58"
}

// loadInstrumentRows returns the cash-market (tpmerc 010) history of the ISIN,
// or every market when it never traded on the cash market.
func loadInstrumentRows(ctx context.Context, q store.Querier, isin string) ([]instrumentRow, error) {
	load := func(where string, args ...any) ([]instrumentRow, error) {
		rows, err := q.QueryContext(ctx, `SELECT codbdi, especi, codneg, COALESCE(first_date,'') FROM instruments WHERE `+where+` ORDER BY first_date, id`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []instrumentRow
		for rows.Next() {
			var r instrumentRow
			var first string
			if err := rows.Scan(&r.codbdi, &r.especi, &r.codneg, &first); err != nil {
				return nil, err
			}
			r.first, _ = civil.Parse(first)
			out = append(out, r)
		}
		return out, rows.Err()
	}
	out, err := load(`codisi = ? AND tpmerc = '010'`, isin)
	if err != nil || len(out) > 0 {
		return out, err
	}
	return load(`codisi = ?`, isin)
}

// classOf classifies one ISIN: the override when there is one, else the rule.
func classOf(ctx context.Context, q store.Querier, isin string) (AssetClass, error) {
	rows, err := loadInstrumentRows(ctx, q, isin)
	if err != nil {
		return AssetClass{}, err
	}
	ac := classifyRows(isin, rows)
	var cls, note string
	err = q.QueryRowContext(ctx, `SELECT class, note FROM asset_classes WHERE isin = ?`, isin).Scan(&cls, &note)
	switch {
	case err == nil:
		ac.RuleClass = ac.Class
		ac.Class, ac.Source, ac.Note, ac.Warning = cls, ClassSourceOverride, note, ""
		ac.Rule = "fixed by the person"
	case !errors.Is(err, sql.ErrNoRows):
		return AssetClass{}, err
	}
	return ac, nil
}

// Classes classifies every ISIN that appears in the portfolio's active movements.
func (s *Service) Classes(ctx context.Context, portfolioName string) (*ClassesResult, error) {
	pf, err := loadPortfolio(ctx, s.db, orDefault(portfolioName))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT isin FROM movements WHERE portfolio_id = ? AND status = 'ativo' AND isin IS NOT NULL AND isin <> '' ORDER BY isin`, pf.ID)
	if err != nil {
		return nil, err
	}
	var isins []string
	for rows.Next() {
		var is string
		if err := rows.Scan(&is); err != nil {
			rows.Close()
			return nil, err
		}
		isins = append(isins, is)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	res := &ClassesResult{Portfolio: pf, Classes: []AssetClass{}, Warnings: []string{}, Notes: ClassNotes}
	for _, is := range isins {
		ac, err := classOf(ctx, s.db, is)
		if err != nil {
			return nil, err
		}
		if t := currentTicker(ctx, s.db, is); t != "" {
			ac.CodNeg = t
		}
		if ac.Warning != "" {
			res.Warnings = append(res.Warnings, ac.Warning)
		}
		res.Classes = append(res.Classes, ac)
	}
	sort.SliceStable(res.Classes, func(i, j int) bool { return res.Classes[i].CodNeg < res.Classes[j].CodNeg })
	res.Revision, err = store.Revision(ctx, s.db)
	return res, err
}

// ClassOf classifies one instrument given by ticker or ISIN.
func (s *Service) ClassOf(ctx context.Context, tickerOrISIN string) (*AssetClass, error) {
	isin, err := s.resolveAny(ctx, tickerOrISIN)
	if err != nil {
		return nil, err
	}
	ac, err := classOf(ctx, s.db, isin)
	if err != nil {
		return nil, err
	}
	if t := currentTicker(ctx, s.db, isin); t != "" {
		ac.CodNeg = t
	}
	return &ac, nil
}

// SetClass fixes the class of an instrument (ticker or ISIN). The base
// revision is bumped: the sales report depends on it.
func (s *Service) SetClass(ctx context.Context, tickerOrISIN, class, note string) (*AssetClass, error) {
	class = strings.ToLower(strings.TrimSpace(class))
	if !validClass[class] {
		return nil, fmt.Errorf("portfolio: unknown class %q (accepted: %s)", class, strings.Join(AllClasses, ", "))
	}
	isin, err := s.resolveAny(ctx, tickerOrISIN)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rev, err := store.BumpRevision(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO asset_classes(isin, class, note, created_at, revision) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(isin) DO UPDATE SET class = excluded.class, note = excluded.note, created_at = excluded.created_at, revision = excluded.revision`,
		isin, class, strings.TrimSpace(note), store.Now(), rev); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.ClassOf(ctx, isin)
}

// UnsetClass removes an override, returning the class the rule gives.
func (s *Service) UnsetClass(ctx context.Context, tickerOrISIN string) (*AssetClass, error) {
	isin, err := s.resolveAny(ctx, tickerOrISIN)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out, err := tx.ExecContext(ctx, `DELETE FROM asset_classes WHERE isin = ?`, isin)
	if err != nil {
		return nil, err
	}
	if n, _ := out.RowsAffected(); n == 0 {
		return nil, fmt.Errorf("portfolio: %s has no class override", isin)
	}
	if _, err := store.BumpRevision(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.ClassOf(ctx, isin)
}

// resolveAny maps a ticker (current) or an ISIN to the ISIN.
func (s *Service) resolveAny(ctx context.Context, tickerOrISIN string) (string, error) {
	v := strings.ToUpper(strings.TrimSpace(tickerOrISIN))
	if v == "" {
		return "", errors.New("portfolio: ticker or ISIN required")
	}
	if isinRe.MatchString(v) {
		var c int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM instruments WHERE codisi = ?`, v).Scan(&c); err != nil {
			return "", err
		}
		if c == 0 {
			return "", fmt.Errorf("portfolio: ISIN %s not in the base", v)
		}
		return v, nil
	}
	last, err := lastTradeDate(ctx, s.db)
	if err != nil {
		return "", err
	}
	return resolveISINAt(ctx, s.db, v, last)
}
