// Package pdftexttest builds small real PDFs from positioned words, so that
// parsers can be tested end to end (bytes -> words -> records) without
// shipping any CVM document.
//
// The page draws a single Form XObject holding the text, like the
// iTextSharp/PDFsharp forms the CVM publishes, and ends with NUL padding
// after %%EOF, like them too.
package pdftexttest

import (
	"bytes"
	"fmt"
	"unicode/utf8"

	"github.com/phbpx/didi/internal/pdftext"
)

// Build renders words (PDF coordinates, origin bottom-left) into a one-page
// A4 PDF. Only page 1 words are used.
func Build(words []pdftext.Word) []byte {
	var content bytes.Buffer
	for _, w := range words {
		if w.Page > 1 {
			continue
		}
		size := w.Size
		if size == 0 {
			size = 8
		}
		fmt.Fprintf(&content, "BT /F1 %.1f Tf %.2f %.2f Td (%s) Tj ET\n", size, w.X, w.Y, escapeWinAnsi(w.Text))
	}
	xobj := content.String()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595.28 841.89] /Resources << /XObject << /Xf1 5 0 R >> >> /Contents 4 0 R >>",
		stream("q 1 0 0 1 0 0 cm /Xf1 Do Q"),
		"<< /Type /XObject /Subtype /Form /BBox [0 0 595.28 841.89] /Matrix [1 0 0 1 0 0] /Resources << /Font << /F1 6 0 R >> >> /Length " +
			fmt.Sprint(len(xobj)) + " >>\nstream\n" + xobj + "\nendstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	b.Write(bytes.Repeat([]byte{0}, 128))
	return b.Bytes()
}

func stream(content string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
}

// escapeWinAnsi encodes text for a PDF literal string in WinAnsiEncoding:
// Latin-1 letters map to the same byte; the few extras that matter here
// (ordinal indicators, dashes) are handled; anything else becomes '?'.
func escapeWinAnsi(s string) string {
	var out bytes.Buffer
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		var c byte
		switch {
		case r == '(' || r == ')' || r == '\\':
			out.WriteByte('\\')
			c = byte(r)
		case r < 0x80:
			c = byte(r)
		case r >= 0xA0 && r <= 0xFF: // Latin-1 supplement == WinAnsi here
			c = byte(r)
		case r == '–':
			c = 0x96
		case r == '—':
			c = 0x97
		default:
			c = '?'
		}
		if c >= 0x80 {
			fmt.Fprintf(&out, "\\%03o", c)
		} else {
			out.WriteByte(c)
		}
	}
	return out.String()
}
