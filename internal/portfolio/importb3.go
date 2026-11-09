package portfolio

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
	"github.com/phbpx/didi/internal/xlsx"
)

// The trading extract ("Negociação") of the B3 investor area (RF-32), as
// exported by the person (xlsx, or csv with ';'). Column names are matched
// after lower-casing and dropping accents; every column must be known, so a
// layout change fails loudly instead of being guessed (PRD-F11 §10 item 2).
//
// Layout assumed (not yet confirmed against a real file: none was available
// when F11.3 was built — the first real import will confirm or break it):
//
//	Data do Negócio | Tipo de Movimentação | Mercado | Prazo/Vencimento | Instituição | Código de Negociação | Quantidade | Preço | Valor
var b3Columns = map[string]string{
	"data do negocio":      "date",
	"tipo de movimentacao": "type",
	"mercado":              "market",
	"prazo/vencimento":     "term",
	"instituicao":          "account",
	"codigo de negociacao": "codneg",
	"quantidade":           "quantity",
	"preco":                "price",
	"preco unitario":       "price",
	"valor":                "value",
	"valor total":          "value",
}

var b3Required = []string{"date", "type", "market", "codneg", "quantity", "price"}

// b3Markets the model covers; anything else (options, forward, futures) is skipped and listed.
var b3Markets = map[string]bool{"mercado a vista": true, "mercado fracionario": true, "a vista": true, "fracionario": true, "vista": true}

// The two extracts of the B3 investor area, told apart by their header row.
const (
	ExtractNegociacao   = "negociacao"   // trades, by trade date (F11.3)
	ExtractMovimentacao = "movimentacao" // everything that went through custody (F11.4, PRD-F11 §7.4)
)

// detectB3 decodes the file (xlsx or csv) and finds the header row of one
// of the two extracts within the first rows.
func detectB3(data []byte) (grid [][]string, hdr int, extract string, err error) {
	if xlsx.IsXLSX(data) {
		grid, err = xlsx.ReadFirstSheet(data)
	} else {
		grid, err = readCSV(data)
	}
	if err != nil {
		return nil, -1, "", err
	}
	for i, row := range grid[:min(len(grid), 20)] {
		var neg, mov int
		for _, c := range row {
			switch foldKey(c) {
			case "data do negocio":
				neg++
			case "entrada/saida", "movimentacao", "produto":
				mov++
			}
		}
		if neg > 0 {
			return grid, i, ExtractNegociacao, nil
		}
		if mov >= 2 {
			return grid, i, ExtractMovimentacao, nil
		}
	}
	return grid, -1, "", errors.New("portfolio: b3: no header of a B3 investor-area extract found (expected 'Data do Negócio' for Negociação, or 'Entrada/Saída', 'Movimentação', 'Produto' for Movimentação); xlsx or csv")
}

// b3Header maps the header row to fields; every column must be known.
func b3Header(row []string, columns map[string]string, required []string, extract string) (map[string]int, error) {
	col := map[string]int{}
	var unknown []string
	for i, h := range row {
		k := foldKey(h)
		if k == "" {
			continue
		}
		field, ok := columns[k]
		if !ok {
			unknown = append(unknown, strings.TrimSpace(h))
			continue
		}
		col[field] = i
	}
	if len(unknown) > 0 {
		var known []string
		for k := range columns {
			known = append(known, k)
		}
		sort.Strings(known)
		return nil, fmt.Errorf("portfolio: b3: unknown column(s) %q — the layout of the %s extract changed; known: %s", unknown, extract, strings.Join(known, ", "))
	}
	for _, need := range required {
		if _, ok := col[need]; !ok {
			return nil, fmt.Errorf("portfolio: b3: %s extract: missing column for %s", extract, need)
		}
	}
	return col, nil
}

// parseB3Extract reads the trading extract from the decoded grid.
func parseB3Extract(grid [][]string, hdr int, portfolio string) (*parsedFile, error) {
	col, err := b3Header(grid[hdr], b3Columns, b3Required, ExtractNegociacao)
	if err != nil {
		return nil, err
	}
	get := func(row []string, field string) string {
		i, ok := col[field]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}

	pf := &parsedFile{}
	for i := hdr + 1; i < len(grid); i++ {
		row := grid[i]
		line := i + 1
		if isBlank(row) {
			continue
		}
		market := foldKey(get(row, "market"))
		if !b3Markets[market] {
			pf.skipped = append(pf.skipped, fmt.Sprintf("line %d: market %q is outside the model (cash and fractional markets only)", line, get(row, "market")))
			continue
		}
		n := NewMovement{Portfolio: portfolio, CodNeg: get(row, "codneg"), Account: get(row, "account")}
		switch foldKey(get(row, "type")) {
		case "compra":
			n.Type = TypeBuy
		case "venda":
			n.Type = TypeSell
		default:
			return nil, fmt.Errorf("portfolio: b3: line %d: unknown 'Tipo de Movimentação' %q (expected Compra or Venda)", line, get(row, "type"))
		}
		var err error
		if n.TradeDate, err = parseB3Date(get(row, "date")); err != nil {
			return nil, fmt.Errorf("portfolio: b3: line %d: date: %w", line, err)
		}
		if n.Quantity, err = parseB3Quantity(get(row, "quantity")); err != nil {
			return nil, fmt.Errorf("portfolio: b3: line %d: quantity: %w", line, err)
		}
		if n.Price, err = parseB3Money(get(row, "price")); err != nil {
			return nil, fmt.Errorf("portfolio: b3: line %d: price: %w", line, err)
		}
		if strings.Contains(market, "fracionario") {
			n.Note = "mercado fracionário"
		}
		if v := get(row, "value"); v != "" {
			if val, err := parseB3Money(v); err == nil {
				if diff := int64(val) - n.Quantity*int64(n.Price); diff > n.Quantity || diff < -n.Quantity {
					pf.warnings = append(pf.warnings, fmt.Sprintf("line %d: 'Valor' %s differs from quantity × price %s; the movement uses quantity × price", line, val, dec.Cents(n.Quantity*int64(n.Price))))
				}
			}
		}
		if err := n.validate(); err != nil {
			return nil, fmt.Errorf("portfolio: b3: line %d: %w", line, err)
		}
		pf.rows = append(pf.rows, parsedRow{line: line, n: n})
	}
	if len(pf.rows) == 0 && len(pf.skipped) == 0 {
		return nil, errors.New("portfolio: b3: the extract has no data lines")
	}
	if len(pf.rows) > 0 {
		pf.warnings = append(pf.warnings, "the B3 extract carries no fees (brokerage, emoluments): average cost excludes them until fees are informed; fees are never estimated")
	}
	return pf, nil
}

func isBlank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// foldKey lower-cases and strips accents, collapsing inner spaces.
func foldKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'á', 'à', 'ã', 'â', 'ä':
			r = 'a'
		case 'é', 'ê', 'è', 'ë':
			r = 'e'
		case 'í', 'ì', 'î', 'ï':
			r = 'i'
		case 'ó', 'ô', 'õ', 'ò', 'ö':
			r = 'o'
		case 'ú', 'ù', 'û', 'ü':
			r = 'u'
		case 'ç':
			r = 'c'
		case ' ':
			r = ' '
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// parseB3Date accepts dd/mm/yyyy, ISO, and an Excel serial number.
func parseB3Date(s string) (civil.Date, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return civil.Date{}, errors.New("empty")
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 20000 && f < 80000 {
		t := xlsx.Serial(f)
		return civil.Of(t.Year(), t.Month(), t.Day()), nil
	}
	if len(s) > 10 && s[10] == ' ' {
		s = s[:10] // "02/01/2024 00:00:00"
	}
	return parseFlexibleDate(s)
}

// parseB3Quantity accepts "100", "100,00", "100.0".
func parseB3Quantity(s string) (int64, error) {
	s = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), ".", ""), ",", ".")
	if strings.Count(s, ".") > 1 {
		return 0, fmt.Errorf("%q is not a quantity", s)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a quantity", s)
	}
	if f != math.Trunc(f) || f <= 0 {
		return 0, fmt.Errorf("%q is not a positive whole quantity", s)
	}
	return int64(f), nil
}

// parseB3Money accepts the Brazilian text forms and a raw float from xlsx.
func parseB3Money(s string) (dec.Cents, error) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "R$"))
	if strings.Contains(s, ",") {
		return parseMoney(s)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", s)
	}
	return dec.Cents(math.Round(f * 100)), nil
}
