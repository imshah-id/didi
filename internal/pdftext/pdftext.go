// Package pdftext extracts positioned words from system-generated PDFs.
//
// It exists because the CVM "Relatório de Proventos" puts all of its content
// inside a Form XObject, which the text helpers of rsc/pdf and its forks do
// not descend into. This package drives the same low-level interpreter but
// follows `Do` into Form XObjects, tracks the full text state, and returns
// glyphs merged into words with page coordinates (origin bottom-left, points).
//
// The interpreter logic is adapted from rsc/pdf (BSD-3). Only simple fonts
// are handled, which is what these PDFs use.
package pdftext

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/ledongthuc/pdf"
)

// Word is a run of glyphs on one baseline with no intervening space.
type Word struct {
	Page int
	X    float64 // left edge
	X1   float64 // right edge
	Y    float64 // baseline (PDF coordinates: larger is higher on the page)
	Size float64 // font size in points
	Text string
}

// glyph is one rendered character.
type glyph struct {
	page       int
	x, y, w, s float64
	ch         rune
}

type matrix [3][3]float64

var ident = matrix{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}

func (x matrix) mul(y matrix) matrix {
	var z matrix
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			for k := 0; k < 3; k++ {
				z[i][j] += x[i][k] * y[k][j]
			}
		}
	}
	return z
}

type gstate struct {
	CTM   matrix
	Tm    matrix
	Tlm   matrix
	Tf    *pdf.Font
	Tfs   float64
	Tc    float64
	Tw    float64
	Th    float64
	Tl    float64
	Trise float64
}

// ExtractFile reads a PDF from disk. Trailing NUL padding, as produced by
// some generators after %%EOF, is tolerated.
func ExtractFile(path string) (Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	return Extract(data)
}

// Result is the extracted text plus anything that went wrong on the way.
type Result struct {
	Words []Word
	// Warnings lists content streams that ended with an error. The words
	// read before the error are kept; callers that need the whole document
	// must verify its expected structure rather than trust silence.
	Warnings []string
}

// Extract returns the words of every page, in reading order (page, top to
// bottom, left to right).
func Extract(data []byte) (res Result, err error) {
	data = bytes.TrimRight(data, "\x00\r\n\t ")
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		return res, errors.New("pdftext: not a PDF")
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("pdftext: malformed PDF: %v", r)
		}
	}()
	rd, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return res, fmt.Errorf("pdftext: %w", err)
	}
	var glyphs []glyph
	ex := &extractor{glyphs: &glyphs}
	for i := 1; i <= rd.NumPage(); i++ {
		p := rd.Page(i)
		if p.V.IsNull() {
			continue
		}
		ex.page = i
		g := gstate{Th: 1, CTM: ident, Tm: ident, Tlm: ident}
		ex.run(p.V.Key("Contents"), p.Resources(), g, 0)
	}
	res.Words = mergeWords(glyphs)
	res.Warnings = ex.warnings
	return res, nil
}

type extractor struct {
	page     int
	glyphs   *[]glyph
	warnings []string
}

const maxDepth = 8

// run interprets one content stream (a page or a Form XObject).
//
// PDFsharp (used by the CVM since late 2026) writes FlateDecode streams that
// Go's zlib reader finishes with io.ErrUnexpectedEOF instead of io.EOF; the
// library turns that into a panic after having delivered every byte. We
// recover per stream, keep what was read and record a warning.
func (ex *extractor) run(strm pdf.Value, res pdf.Value, g gstate, depth int) {
	if strm.IsNull() || depth > maxDepth {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			ex.warnings = append(ex.warnings, fmt.Sprintf("page %d, depth %d: %v", ex.page, depth, r))
		}
	}()
	fonts := map[string]*pdf.Font{}
	font := func(name string) *pdf.Font {
		if f, ok := fonts[name]; ok {
			return f
		}
		f := &pdf.Font{V: res.Key("Font").Key(name)}
		fonts[name] = f
		return f
	}
	var stack []gstate

	showText := func(s string) {
		if g.Tf == nil {
			return
		}
		decoded := g.Tf.Encoder().Decode(s)
		n := 0
		for _, ch := range decoded {
			var w0 float64
			if n < len(s) {
				w0 = g.Tf.Width(int(s[n]))
			}
			n++
			trm := matrix{{g.Tfs * g.Th, 0, 0}, {0, g.Tfs, 0}, {0, g.Trise, 1}}.mul(g.Tm).mul(g.CTM)
			*ex.glyphs = append(*ex.glyphs, glyph{
				page: ex.page, x: trm[2][0], y: trm[2][1],
				w: w0 / 1000 * trm[0][0], s: math.Abs(trm[1][1]), ch: ch,
			})
			tx := w0/1000*g.Tfs + g.Tc
			if ch == ' ' {
				tx += g.Tw
			}
			tx *= g.Th
			g.Tm = matrix{{1, 0, 0}, {0, 1, 0}, {tx, 0, 1}}.mul(g.Tm)
		}
	}
	nextLine := func() {
		g.Tlm = matrix{{1, 0, 0}, {0, 1, 0}, {0, -g.Tl, 1}}.mul(g.Tlm)
		g.Tm = g.Tlm
	}

	pdf.Interpret(strm, func(stk *pdf.Stack, op string) {
		args := popArgs(stk)
		num := func(i int) float64 {
			if i < len(args) {
				return args[i].Float64()
			}
			return 0
		}
		switch op {
		case "cm":
			if len(args) == 6 {
				var m matrix
				for i := 0; i < 6; i++ {
					m[i/2][i%2] = args[i].Float64()
				}
				m[2][2] = 1
				g.CTM = m.mul(g.CTM)
			}
		case "q":
			stack = append(stack, g)
		case "Q":
			if n := len(stack); n > 0 {
				g = stack[n-1]
				stack = stack[:n-1]
			}
		case "BT":
			g.Tm, g.Tlm = ident, ident
		case "T*":
			nextLine()
		case "Tc":
			g.Tc = num(0)
		case "Tw":
			g.Tw = num(0)
		case "Tz":
			g.Th = num(0) / 100
		case "TL":
			g.Tl = num(0)
		case "Ts":
			g.Trise = num(0)
		case "TD":
			g.Tl = -num(1)
			g.Tlm = matrix{{1, 0, 0}, {0, 1, 0}, {num(0), num(1), 1}}.mul(g.Tlm)
			g.Tm = g.Tlm
		case "Td":
			g.Tlm = matrix{{1, 0, 0}, {0, 1, 0}, {num(0), num(1), 1}}.mul(g.Tlm)
			g.Tm = g.Tlm
		case "Tm":
			if len(args) == 6 {
				var m matrix
				for i := 0; i < 6; i++ {
					m[i/2][i%2] = args[i].Float64()
				}
				m[2][2] = 1
				g.Tm, g.Tlm = m, m
			}
		case "Tf":
			if len(args) == 2 {
				g.Tf = font(args[0].Name())
				g.Tfs = args[1].Float64()
			}
		case "Tj":
			if len(args) == 1 {
				showText(args[0].RawString())
			}
		case "'":
			nextLine()
			if len(args) == 1 {
				showText(args[0].RawString())
			}
		case "\"":
			if len(args) == 3 {
				g.Tw, g.Tc = num(0), num(1)
				nextLine()
				showText(args[2].RawString())
			}
		case "TJ":
			if len(args) == 1 {
				arr := args[0]
				for i := 0; i < arr.Len(); i++ {
					el := arr.Index(i)
					if el.Kind() == pdf.String {
						showText(el.RawString())
					} else {
						tx := -el.Float64() / 1000 * g.Tfs * g.Th
						g.Tm = matrix{{1, 0, 0}, {0, 1, 0}, {tx, 0, 1}}.mul(g.Tm)
					}
				}
			}
		case "Do":
			if len(args) != 1 {
				return
			}
			xobj := res.Key("XObject").Key(args[0].Name())
			if xobj.IsNull() || xobj.Key("Subtype").Name() != "Form" {
				return
			}
			inner := g
			if mtx := xobj.Key("Matrix"); mtx.Kind() == pdf.Array && mtx.Len() == 6 {
				var m matrix
				for i := 0; i < 6; i++ {
					m[i/2][i%2] = mtx.Index(i).Float64()
				}
				m[2][2] = 1
				inner.CTM = m.mul(g.CTM)
			}
			res2 := xobj.Key("Resources")
			if res2.IsNull() {
				res2 = res
			}
			ex.run(xobj, res2, inner, depth+1)
		}
	})
}

func popArgs(stk *pdf.Stack) []pdf.Value {
	n := stk.Len()
	args := make([]pdf.Value, n)
	for i := n - 1; i >= 0; i-- {
		args[i] = stk.Pop()
	}
	return args
}

// mergeWords groups glyphs into words: same page, same baseline (within a
// fraction of the font size) and no horizontal gap larger than a third of
// the font size. Spaces always split.
func mergeWords(gs []glyph) []Word {
	sort.SliceStable(gs, func(i, j int) bool {
		a, b := gs[i], gs[j]
		if a.page != b.page {
			return a.page < b.page
		}
		if math.Abs(a.y-b.y) > 0.5 {
			return a.y > b.y // top of page first
		}
		return a.x < b.x
	})
	var words []Word
	var cur *Word
	var lastRight float64
	flush := func() {
		if cur != nil && strings.TrimSpace(cur.Text) != "" {
			words = append(words, *cur)
		}
		cur = nil
	}
	for _, g := range gs {
		if g.ch == ' ' || g.ch == ' ' {
			flush()
			continue
		}
		tol := g.s / 3
		if tol < 1 {
			tol = 1
		}
		if cur != nil && (cur.Page != g.page || math.Abs(cur.Y-g.y) > g.s/4+0.5 || g.x-lastRight > tol || g.x < lastRight-tol) {
			flush()
		}
		if cur == nil {
			cur = &Word{Page: g.page, X: g.x, Y: g.y, Size: g.s}
		}
		cur.Text += string(g.ch)
		lastRight = g.x + g.w
		cur.X1 = lastRight
	}
	flush()
	return words
}
