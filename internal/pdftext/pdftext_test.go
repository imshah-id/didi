package pdftext_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/pdftext"
)

// buildPDF assembles a minimal, uncompressed PDF whose page draws a Form
// XObject that contains the text, mimicking what iTextSharp produces for the
// CVM reports. Offsets in the xref table are computed, so the file is valid.
func buildPDF(xobjContent string) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /XObject << /Xf1 5 0 R >> >> /Contents 4 0 R >>",
		streamObj("q 1 0 0 1 0 0 cm /Xf1 Do Q"),
		"<< /Type /XObject /Subtype /Form /BBox [0 0 595 842] /Matrix [1 0 0 1 0 0] /Resources << /Font << /F1 6 0 R >> >> /Length " +
			fmt.Sprint(len(xobjContent)) + " >>\nstream\n" + xobjContent + "\nendstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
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
	// Padding after %%EOF, as seen in real CVM files.
	b.Write(bytes.Repeat([]byte{0}, 64))
	return b.Bytes()
}

func streamObj(content string) string {
	return fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content)
}

func TestExtractsTextInsideFormXObject(t *testing.T) {
	content := "BT /F1 10 Tf 58.7 700 Td (BRPETRACNPR6) Tj ET\n" +
		"BT /F1 10 Tf 124.9 700 Td (0,67407131) Tj ET\n" +
		"BT /F1 10 Tf 58.7 680 Td [(Data) -800 (Aprova\\347\\343o)] TJ ET\n" +
		"BT /F1 8 Tf 1 0 0 1 300 660 Tm (A Vista) Tj ET"
	res, err := pdftext.Extract(buildPDF(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings: %v", res.Warnings)
	}
	words := res.Words
	var got []string
	for _, w := range words {
		got = append(got, fmt.Sprintf("%s@%.0f,%.0f", w.Text, w.X, w.Y))
	}
	want := []string{"BRPETRACNPR6@59,700", "0,67407131@125,700", "Data@59,680", "Aprovação@", "A@300,660", "Vista@"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("word %d = %s, want prefix %s", i, got[i], want[i])
		}
	}
	// Reading order: higher Y first, then X.
	if !sort.SliceIsSorted(words, func(i, j int) bool {
		if words[i].Y != words[j].Y {
			return words[i].Y > words[j].Y
		}
		return words[i].X < words[j].X
	}) {
		t.Error("words not in reading order")
	}
}

func TestRejectsNonPDF(t *testing.T) {
	if _, err := pdftext.Extract([]byte("<html>not a pdf</html>")); err == nil {
		t.Fatal("expected error")
	}
}

// TestRealSamples runs over a directory of real CVM PDFs when DIDI_PDF_DIR is
// set, printing word counts so they can be compared with another extractor.
func TestRealSamples(t *testing.T) {
	dir := os.Getenv("DIDI_PDF_DIR")
	if dir == "" {
		t.Skip("DIDI_PDF_DIR not set")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.pdf"))
	if len(files) == 0 {
		t.Skip("no PDFs")
	}
	failed := 0
	for _, f := range files {
		res, err := pdftext.ExtractFile(f)
		if err != nil {
			t.Logf("%s: %v", filepath.Base(f), err)
			failed++
			continue
		}
		var isins int
		for _, w := range res.Words {
			if strings.HasPrefix(w.Text, "BR") && len(w.Text) >= 9 {
				isins++
			}
		}
		t.Logf("%s: %d words, %d ISIN-like, %d warnings", filepath.Base(f), len(res.Words), isins, len(res.Warnings))
	}
	if failed > 0 {
		t.Errorf("%d of %d files failed", failed, len(files))
	}
}
