// Package proventos parses the CVM "Relatório de Proventos" (the Empresas.NET
// Formulário de Proventos rendered to PDF) into structured records.
//
// It works on positioned words (see internal/pdftext): the form is generated
// by a system and lays its fields out in fixed columns, so the parser anchors
// on the header labels and reads cells by column. It has no network and no
// database; failures are reported as Problems so the caller can keep the
// document as "pendente" instead of guessing.
//
// Facts learned from 110 real reports (2026) that shaped this parser:
//   - gross values carry eleven significant decimals (e.g. 0,13188276162);
//   - ISIN and value cells wrap at arbitrary points onto a second baseline;
//   - rows paid in installments ("Parcelado") leave the payment date blank
//     and list the installments in a separate table, with a dot as decimal
//     separator and sometimes without a date yet; that table is not keyed by
//     ISIN;
//   - the same form also reports debentures (ISIN …DBS…), BDRs and units;
//   - the first forms (sent until 03/11/2022) print the payment date as
//     MM/DD/YYYY; later legacy forms keep US timestamps in the header but
//     dd/mm in that cell; "01/01/0001" is an empty date; the company name
//     may be blank (see resolvePaymentDates and AdoptCompany).
package proventos

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/pdftext"
	"github.com/phbpx/didi/internal/types/civil"
)

// ValueScale is the number of decimals kept for gross values per unit: the
// form prints eleven, all of them significant in real data.
const ValueScale = 11

// Report is one parsed Formulário de Proventos.
type Report struct {
	Company          string        `json:"company"`
	CompanyFromIndex bool          `json:"company_from_index,omitempty"` // the form left the name blank; taken from the IPE index
	LinkedDocDate    civil.Date    `json:"linked_doc_date"`              // "Protocolo IPE" block: date of the corporate document
	LinkedDocCode    string        `json:"linked_doc_code"`              // e.g. 009512IPE140120260104192086-89
	LinkedDocText    string        `json:"linked_doc_text"`              // category/type/subject text next to it, raw
	CorporateAct     string        `json:"corporate_act"`                // text under "Ato Societário" (AGO/E, RCA, Outros...)
	ApprovalDate     civil.Date    `json:"approval_date"`
	LastDateWith     civil.Date    `json:"last_date_with_rights"` // data-com
	Protocol         string        `json:"protocol"`
	Version          int           `json:"version"`
	SentDate         civil.Date    `json:"sent_date"`
	Lines            []Line        `json:"lines"`
	Installments     []Installment `json:"installments,omitempty"`
	// Problems are validation failures. A Report with Problems must not
	// produce confirmed events.
	Problems []string `json:"problems,omitempty"`
}

// Line is one ISIN row of the proventos table.
type Line struct {
	ISIN        string     `json:"isin"`
	GrossValue  int64      `json:"gross_value"` // scaled by 10^ValueScale
	GrossText   string     `json:"gross_text"`  // as printed, e.g. "0,08130019210"
	BasePeriod  string     `json:"base_period"` // Anual, Mensal, 1º Trimestre...
	FiscalYear  string     `json:"fiscal_year"`
	Updated     string     `json:"updated"`      // Sim / Não
	PaymentForm string     `json:"payment_form"` // A Vista / Parcelado
	PaymentDate civil.Date `json:"payment_date"` // zero when Parcelado (see Installments)

	paymentText string // the cell as printed; resolved once the header is known
}

// Installment is one row of the "Parcelamento" table. The date may be unset
// when the company has not fixed it yet.
type Installment struct {
	PaymentDate civil.Date `json:"payment_date"`
	GrossValue  int64      `json:"gross_value"`
	GrossText   string     `json:"gross_text"`
}

// line is a group of words sharing a baseline.
type line struct {
	page  int
	y     float64
	words []pdftext.Word
}

func (l line) text(minX, maxX float64) string {
	var parts []string
	for _, w := range l.words {
		if w.X >= minX && w.X < maxX {
			parts = append(parts, w.Text)
		}
	}
	return strings.Join(parts, " ")
}

func (l line) has(text string) bool {
	for _, w := range l.words {
		if w.Text == text {
			return true
		}
	}
	return false
}

// groupLines clusters words by page and baseline, top of page first.
func groupLines(words []pdftext.Word) []line {
	sorted := append([]pdftext.Word(nil), words...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Page != sorted[j].Page {
			return sorted[i].Page < sorted[j].Page
		}
		if math.Abs(sorted[i].Y-sorted[j].Y) > 1.5 {
			return sorted[i].Y > sorted[j].Y
		}
		return sorted[i].X < sorted[j].X
	})
	var out []line
	for _, w := range sorted {
		if n := len(out); n > 0 && out[n-1].page == w.Page && math.Abs(out[n-1].y-w.Y) <= 1.5 {
			out[n-1].words = append(out[n-1].words, w)
			continue
		}
		out = append(out, line{page: w.Page, y: w.Y, words: []pdftext.Word{w}})
	}
	return out
}

// The form has two header columns; the right one starts around x=245.
const rightColX = 240

var (
	// dd/mm/yyyy (current forms) or M/D/YYYY with an optional 12-hour time
	// (forms generated until early 2023 printed .NET US-culture timestamps,
	// e.g. "2/15/2023 12:00:00 AM").
	dateRe = regexp.MustCompile(`^\d{1,2}/\d{1,2}/\d{4}(\s+\d{1,2}:\d{2}:\d{2}\s*[AP]M)?$`)
	isinRe = regexp.MustCompile(`^BR[A-Z0-9]{10}$`)
	// "43,19151884000", "1.234,56", "1412,877" (no thousands separator) or
	// "0.16603820000" (installments table).
	valueRe = regexp.MustCompile(`^\d+(\.\d{3})*,\d+$|^\d+\.\d+$`)
	intRe   = regexp.MustCompile(`^\d+$`)
)

// Parse turns the words of one PDF into a Report. It returns an error only
// when the document does not look like a Formulário de Proventos at all;
// field-level failures go to Report.Problems.
func Parse(words []pdftext.Word) (*Report, error) {
	lines := groupLines(words)
	if len(lines) == 0 {
		return nil, fmt.Errorf("proventos: no text")
	}
	rep := &Report{}
	problem := func(format string, args ...any) {
		rep.Problems = append(rep.Problems, fmt.Sprintf(format, args...))
	}

	// --- header block -----------------------------------------------------
	idx := func(pred func(line) bool) int {
		for i, l := range lines {
			if pred(l) {
				return i
			}
		}
		return -1
	}
	iDenom := idx(func(l line) bool { return l.has("Denominação") && l.has("Social") })
	iAto := idx(func(l line) bool { return l.has("Ato") && l.has("Societário") })
	iAprov := idx(func(l line) bool { return l.has("Data") && l.has("Aprovação") })
	iProto := idx(func(l line) bool { return l.has("Protocolo") && l.has("Provento") })
	iISIN := idx(func(l line) bool { return l.has("Código") && l.has("ISIN") })
	if iDenom < 0 || iAto < 0 || iAprov < 0 || iProto < 0 || iISIN < 0 || !(iDenom < iAto && iAto < iAprov && iAprov < iProto && iProto < iISIN) {
		return nil, fmt.Errorf("proventos: header labels not found or out of order (denominação=%d ato=%d aprovação=%d protocolo=%d isin=%d)",
			iDenom, iAto, iAprov, iProto, iISIN)
	}

	// Company: left column between "Denominação Social" and "Ato Societário".
	var company, linked []string
	for _, l := range lines[iDenom+1 : iAto] {
		if t := l.text(0, rightColX); t != "" {
			company = append(company, t)
		}
		if t := l.text(rightColX, math.Inf(1)); t != "" {
			linked = append(linked, t)
		}
	}
	rep.Company = strings.Join(company, " ")
	// The right column keeps flowing beside and under "Ato Societário"
	// (category/type/subject of the linked document) until the approval row.
	for _, l := range lines[iAto:iAprov] {
		if t := l.text(rightColX, math.Inf(1)); t != "" {
			linked = append(linked, t)
		}
	}
	rep.LinkedDocText = strings.Join(linked, " ")
	if toks := strings.Fields(rep.LinkedDocText); len(toks) >= 2 && dateRe.MatchString(toks[0]) {
		rep.LinkedDocDate, _ = parseDate(toks[0])
		rep.LinkedDocCode = toks[1]
		rep.LinkedDocText = strings.Join(toks[2:], " ")
	}
	var act []string
	for _, l := range lines[iAto+1 : iAprov] {
		if t := l.text(0, rightColX); t != "" {
			act = append(act, t)
		}
	}
	rep.CorporateAct = strings.Join(act, " ")

	// Approval / data-com: first line after the label row that has dates.
	legacy := false // header dates printed as .NET US-culture timestamps
	if l, ok := nextLineWith(lines, iAprov, dateRe); ok {
		var err error
		legacy = len(strings.Fields(l.text(0, rightColX))) > 1
		if rep.ApprovalDate, err = parseDate(l.text(0, rightColX)); err != nil {
			problem("data de aprovação: %v", err)
		}
		if rep.LastDateWith, err = parseDate(l.text(rightColX, math.Inf(1))); err != nil {
			problem("último dia com direitos: %v", err)
		}
	} else {
		problem("linha de datas de aprovação não encontrada")
	}

	// Protocol / version / sent date.
	if l, ok := nextLineWith(lines, iProto, intRe); ok {
		rep.Protocol = strings.TrimSpace(l.text(0, rightColX))
		if v, err := strconv.Atoi(strings.TrimSpace(l.text(rightColX, 330))); err == nil {
			rep.Version = v
		} else {
			problem("versão: %q", l.text(rightColX, 330))
		}
		var err error
		if rep.SentDate, err = parseDate(l.text(330, math.Inf(1))); err != nil {
			problem("data de envio: %v", err)
		}
	} else {
		problem("linha de protocolo não encontrada")
	}

	// --- proventos table --------------------------------------------------
	cols, err := tableColumns(lines, iISIN)
	if err != nil {
		return nil, err
	}
	bodyStart := iISIN + 1
	for bodyStart < len(lines) && isTableHeader(lines[bodyStart]) {
		bodyStart++
	}
	iParc := -1
	for i := bodyStart; i < len(lines); i++ {
		if lines[i].has("Parcelamento") {
			iParc = i
			break
		}
	}
	bodyEnd := len(lines)
	if iParc >= 0 {
		bodyEnd = iParc
	} else {
		problem("seção Parcelamento não encontrada: o documento pode estar truncado")
	}
	rep.Lines = parseRows(lines[bodyStart:bodyEnd], cols, problem)
	resolvePaymentDates(rep, legacy, problem)
	if len(rep.Lines) == 0 {
		problem("nenhuma linha de provento encontrada")
	}

	// --- installments -----------------------------------------------------
	if iParc >= 0 {
		rep.Installments = parseInstallments(lines[iParc+1:], problem)
	}

	validate(rep, problem)
	return rep, nil
}

func nextLineWith(lines []line, from int, re *regexp.Regexp) (line, bool) {
	for i := from + 1; i < len(lines) && i <= from+3; i++ {
		for _, w := range lines[i].words {
			if re.MatchString(w.Text) {
				return lines[i], true
			}
		}
	}
	return line{}, false
}

// columns holds the x anchor of each table column, in order:
// ISIN, Valor, Período, Exercício, Atualização, Forma, Data Pagamento.
type columns struct {
	x []float64
}

func (c columns) index(x float64) int {
	best, bestD := -1, math.Inf(1)
	for i, cx := range c.x {
		if d := x - cx; d >= -6 && d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

// tableColumns finds the header labels around the "Código ISIN" line. The
// labels sit on two or three baselines ("Valor Bruto" above "(R$/Unidade)"),
// so neighbouring lines within 16pt are considered, above and below.
func tableColumns(lines []line, iISIN int) (columns, error) {
	var hdrWords []pdftext.Word
	for i := iISIN - 2; i <= iISIN+3 && i < len(lines); i++ {
		if i >= 0 && math.Abs(lines[i].y-lines[iISIN].y) <= 16 {
			hdrWords = append(hdrWords, lines[i].words...)
		}
	}
	want := []struct {
		label string
		minX  float64
	}{
		{"Código", 0}, {"Valor", 100}, {"Período", 150}, {"Exec", 230},
		{"Haverá", 300}, {"Forma", 360}, {"Data", 440},
	}
	var c columns
	for _, w := range want {
		found := false
		for _, hw := range hdrWords {
			if strings.HasPrefix(hw.Text, w.label) && hw.X >= w.minX {
				c.x = append(c.x, hw.X)
				found = true
				break
			}
		}
		if !found {
			return c, fmt.Errorf("proventos: table column %q not found", w.label)
		}
	}
	return c, nil
}

func isTableHeader(l line) bool {
	for _, w := range l.words {
		switch w.Text {
		case "(R$/Unidade)", "Base", "Social", "Atualização", "Pagamento", "Bruto", "de", "Data", "Forma", "Haverá":
			return true
		}
	}
	return false
}

// parseRows groups table lines into ISIN rows. A new row starts when the
// ISIN column holds a token beginning with "BR" and the previous row's ISIN
// is complete; other lines continue the previous row (wrapped ISIN, wrapped
// value, wrapped text on a slightly different baseline).
func parseRows(body []line, cols columns, problem func(string, ...any)) []Line {
	type cell struct{ parts []string }
	var rows [][]cell
	for _, l := range body {
		cells := make(map[int][]string)
		for _, w := range l.words {
			if i := cols.index(w.X); i >= 0 {
				cells[i] = append(cells[i], w.Text)
			}
		}
		if len(cells) == 0 {
			continue
		}
		isinTok := strings.Join(cells[0], "")
		curComplete := len(rows) == 0 || len(strings.Join(rows[len(rows)-1][0].parts, "")) >= 12
		if strings.HasPrefix(isinTok, "BR") && curComplete {
			rows = append(rows, make([]cell, len(cols.x)))
		}
		if len(rows) == 0 {
			problem("linha de tabela antes do primeiro ISIN: %q", l.text(0, math.Inf(1)))
			continue
		}
		cur := rows[len(rows)-1]
		for i, parts := range cells {
			cur[i].parts = append(cur[i].parts, parts...)
		}
	}
	var out []Line
	for _, r := range rows {
		ln := Line{
			ISIN:        strings.Join(r[0].parts, ""),
			GrossText:   strings.Join(r[1].parts, ""),
			BasePeriod:  strings.Join(r[2].parts, " "),
			FiscalYear:  strings.Join(r[3].parts, " "),
			Updated:     strings.Join(r[4].parts, " "),
			PaymentForm: strings.Join(r[5].parts, " "),
		}
		var err error
		if ln.GrossValue, err = parseValue(ln.GrossText); err != nil {
			problem("ISIN %s: valor bruto %q: %v", ln.ISIN, ln.GrossText, err)
		}
		// The payment date is blank for "Parcelado" rows (see the
		// installments table) and, in some real reports, for "A Vista" rows
		// whose date the company has not fixed yet. Both are legitimate: the
		// date stays unset; only data-com matters for price adjustment.
		// How to read it depends on the generation of the form, known only
		// from the header: see resolvePaymentDates.
		ln.paymentText = strings.Join(r[6].parts, " ")
		out = append(out, ln)
	}
	return out
}

// parseInstallments reads the "Parcelamento" table: one installment per
// line, date on the left (possibly absent: not fixed yet), value on the
// right with a dot as decimal separator.
func parseInstallments(after []line, problem func(string, ...any)) []Installment {
	var out []Installment
	for _, l := range after {
		if l.has("Dia") || l.has("Parcelas") || l.has("Bruto") || l.has("(R$/Unidade)") {
			continue // header of the installments table
		}
		left := strings.TrimSpace(l.text(0, 280))
		right := strings.ReplaceAll(strings.TrimSpace(l.text(280, math.Inf(1))), " ", "")
		if right == "" || !valueRe.MatchString(right) {
			break // anything else below the table ends it
		}
		ins := Installment{GrossText: right}
		if left != "" && !emptyDotNetDateRe.MatchString(left) { // .NET's empty date: not fixed yet
			d, err := parseDate(left)
			if err != nil {
				problem("parcela: data %q: %v", left, err)
			}
			ins.PaymentDate = d
		}
		var err error
		if ins.GrossValue, err = parseValue(right); err != nil {
			problem("parcela: valor %q: %v", right, err)
		}
		out = append(out, ins)
	}
	return out
}

// ProblemNoCompany is reported when the form leaves "Denominação Social"
// blank, as the first forms of 2022 often did. A caller that knows the
// company from another source (the IPE index) may fill Report.Company and
// drop this problem with AdoptCompany.
const ProblemNoCompany = "denominação social vazia"

// AdoptCompany fills a blank company name from a trusted outside source and
// clears the corresponding problem. It reports whether it did.
func (r *Report) AdoptCompany(name string) bool {
	name = strings.TrimSpace(name)
	if r.Company != "" || name == "" {
		return false
	}
	r.Company, r.CompanyFromIndex = name, true
	kept := r.Problems[:0]
	for _, p := range r.Problems {
		if p != ProblemNoCompany {
			kept = append(kept, p)
		}
	}
	r.Problems = kept
	return true
}

// validate applies the acceptance rules of PRD-F6 RF-12.
func validate(rep *Report, problem func(string, ...any)) {
	if rep.Company == "" {
		problem(ProblemNoCompany)
	}
	if rep.Protocol == "" {
		problem("protocolo do provento vazio")
	}
	if rep.ApprovalDate.IsZero() || rep.LastDateWith.IsZero() {
		return
	}
	if rep.LastDateWith.Before(rep.ApprovalDate) {
		problem("último dia com direitos (%s) anterior à aprovação (%s)", rep.LastDateWith, rep.ApprovalDate)
	}
	parcelado := false
	for _, ln := range rep.Lines {
		if !isinRe.MatchString(ln.ISIN) {
			problem("ISIN inválido %q", ln.ISIN)
		}
		if ln.GrossValue <= 0 {
			problem("ISIN %s: valor bruto não positivo", ln.ISIN)
		}
		if !ln.PaymentDate.IsZero() && ln.PaymentDate.Before(rep.LastDateWith) {
			problem("ISIN %s: pagamento (%s) anterior ao último dia com direitos (%s)", ln.ISIN, ln.PaymentDate, rep.LastDateWith)
		}
		if strings.EqualFold(ln.PaymentForm, "Parcelado") {
			parcelado = true
		}
	}
	if parcelado && len(rep.Installments) == 0 {
		problem("pagamento parcelado sem tabela de parcelas")
	}
	for _, ins := range rep.Installments {
		if !ins.PaymentDate.IsZero() && ins.PaymentDate.Before(rep.LastDateWith) {
			problem("parcela em %s anterior ao último dia com direitos (%s)", ins.PaymentDate, rep.LastDateWith)
		}
	}
}

// The payment-date cell of the first forms (PRD-F6 §14, 15/11/2026). Measured
// on the 193 legacy forms of the real base: every form SENT up to 03/11/2022
// prints the cell as MM/DD/YYYY without a time; from 04/11/2022 on it is
// dd/mm/yyyy, while the header kept its US timestamps until early 2023. On
// 04/11/2022 itself both renderings exist. A cell of "01/01/0001" is .NET's
// empty date: the company had not fixed the payment.
var (
	lastUSPaymentDay  = civil.Of(2022, 11, 3)
	mixedPaymentDay   = civil.Of(2022, 11, 4)
	emptyDotNetDateRe = regexp.MustCompile(`^0?1/0?1/0001\b`)
)

// resolvePaymentDates turns each line's payment cell into a date.
func resolvePaymentDates(rep *Report, legacy bool, problem func(string, ...any)) {
	for i := range rep.Lines {
		ln := &rep.Lines[i]
		text := strings.TrimSpace(ln.paymentText)
		// Blank for "Parcelado" rows (see the installments table) and, in
		// some real reports, for "A Vista" rows whose date the company has
		// not fixed yet. Both are legitimate: the date stays unset; only
		// data-com matters for price adjustment.
		if text == "" || emptyDotNetDateRe.MatchString(text) {
			continue
		}
		d, err := paymentDate(text, legacy, rep.SentDate, rep.LastDateWith)
		if err != nil {
			problem("ISIN %s: data de pagamento: %v", ln.ISIN, err)
			continue
		}
		ln.PaymentDate = d
	}
}

func paymentDate(text string, legacy bool, sent, com civil.Date) (civil.Date, error) {
	br, brErr := parseDateOrder(text, false)
	hasTime := len(strings.Fields(text)) > 1
	if !legacy || hasTime || sent.IsZero() || sent.After(mixedPaymentDay) {
		return br, brErr // parseDate semantics: US only with a time component
	}
	us, usErr := parseDateOrder(text, true)
	if !sent.After(lastUSPaymentDay) {
		return us, usErr
	}
	// The cut-over day: keep the reading that is a date and is not before
	// the data-com; when that does not single one out, do not guess.
	okBR := brErr == nil && (com.IsZero() || !br.Before(com))
	okUS := usErr == nil && (com.IsZero() || !us.Before(com))
	switch {
	case okBR && okUS && br == us:
		return br, nil
	case okBR && !okUS:
		return br, nil
	case okUS && !okBR:
		return us, nil
	}
	return civil.Date{}, fmt.Errorf("%q: day and month cannot be told apart in a form sent on %s", text, sent)
}

// parseDate accepts "dd/mm/yyyy" and the legacy "M/D/YYYY h:mm:ss AM"
// (US order whenever a time component is present).
func parseDate(s string) (civil.Date, error) {
	return parseDateOrder(s, false)
}

// parseDateOrder is parseDate with the order forced to month/day when us is
// true; a time component forces it regardless.
func parseDateOrder(s string, us bool) (civil.Date, error) {
	s = strings.TrimSpace(s)
	if !dateRe.MatchString(s) {
		return civil.Date{}, fmt.Errorf("%q is not dd/mm/yyyy", s)
	}
	fields := strings.Fields(s)
	parts := strings.Split(fields[0], "/")
	a, b, y := parts[0], parts[1], parts[2]
	usOrder := us || len(fields) > 1 // a time component means .NET US culture
	day, month := a, b
	if usOrder {
		day, month = b, a
	}
	d, err := civil.Parse(fmt.Sprintf("%s-%02s-%02s", y, month, day))
	if err != nil {
		return civil.Date{}, fmt.Errorf("%q: %w", s, err)
	}
	return d, nil
}

// parseValue converts "43,19151884000", "1.234,56" or "0.16603820000" to an
// integer scaled by 10^ValueScale. Extra decimals must be zero; the value
// is never rounded.
func parseValue(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if !valueRe.MatchString(s) {
		return 0, fmt.Errorf("not a decimal")
	}
	var intPart, frac string
	if strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ".", "")
		intPart, frac, _ = strings.Cut(s, ",")
	} else {
		intPart, frac, _ = strings.Cut(s, ".")
	}
	if len(frac) > ValueScale {
		if strings.Trim(frac[ValueScale:], "0") != "" {
			return 0, fmt.Errorf("more than %d significant decimals", ValueScale)
		}
		frac = frac[:ValueScale]
	}
	frac += strings.Repeat("0", ValueScale-len(frac))
	return strconv.ParseInt(intPart+frac, 10, 64)
}

// FormatValue renders a scaled value as a decimal string with ValueScale places.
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
