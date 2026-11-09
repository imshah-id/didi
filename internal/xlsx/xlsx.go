// Package xlsx reads the first worksheet of an Office Open XML spreadsheet
// (.xlsx) as a grid of strings, with the standard library only. It covers
// what an exported extract needs: shared strings, inline strings, numbers
// and booleans; formulas are read by their cached value. Dates stored as
// serial numbers come back as numbers; the caller decides (see Serial).
package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
)

// IsXLSX reports whether the bytes look like a zip container (xlsx is one).
func IsXLSX(data []byte) bool {
	return len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 3 && data[3] == 4
}

// ReadFirstSheet returns the rows of the first worksheet. Empty cells inside
// a row are "", and rows are as wide as their last filled cell.
func ReadFirstSheet(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("xlsx: %w", err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	shared, err := readSharedStrings(files["xl/sharedStrings.xml"])
	if err != nil {
		return nil, err
	}
	sheet, err := firstSheetPath(files)
	if err != nil {
		return nil, err
	}
	f := files[sheet]
	if f == nil {
		return nil, fmt.Errorf("xlsx: worksheet %s not in the archive", sheet)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return parseSheet(rc, shared)
}

// Serial converts an Excel serial date (1900 system) to a calendar date.
func Serial(v float64) time.Time {
	return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).Add(time.Duration(v * 24 * float64(time.Hour)))
}

func readSharedStrings(f *zip.File) ([]string, error) {
	if f == nil {
		return nil, nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var out []string
	var cur strings.Builder
	inSI, inT := false, false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("xlsx: sharedStrings: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "t":
				inT = inSI
			}
		case xml.CharData:
			if inT {
				cur.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "si":
				out = append(out, cur.String())
				inSI = false
			}
		}
	}
	return out, nil
}

// firstSheetPath resolves workbook.xml → first <sheet r:id> → rels target.
func firstSheetPath(files map[string]*zip.File) (string, error) {
	wb := files["xl/workbook.xml"]
	if wb == nil {
		return "", errors.New("xlsx: no xl/workbook.xml (not a spreadsheet)")
	}
	rc, err := wb.Open()
	if err != nil {
		return "", err
	}
	var book struct {
		Sheets []struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	err = xml.NewDecoder(rc).Decode(&book)
	rc.Close()
	if err != nil {
		return "", fmt.Errorf("xlsx: workbook: %w", err)
	}
	if len(book.Sheets) == 0 {
		return "", errors.New("xlsx: workbook has no sheets")
	}
	rels := files["xl/_rels/workbook.xml.rels"]
	if rels == nil {
		return "xl/worksheets/sheet1.xml", nil
	}
	rc, err = rels.Open()
	if err != nil {
		return "", err
	}
	var rel struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	err = xml.NewDecoder(rc).Decode(&rel)
	rc.Close()
	if err != nil {
		return "", fmt.Errorf("xlsx: workbook rels: %w", err)
	}
	for _, r := range rel.Rels {
		if r.ID == book.Sheets[0].ID {
			t := strings.TrimPrefix(r.Target, "/")
			if !strings.HasPrefix(t, "xl/") {
				t = path.Join("xl", t)
			}
			return t, nil
		}
	}
	return "xl/worksheets/sheet1.xml", nil
}

func parseSheet(r io.Reader, shared []string) ([][]string, error) {
	dec := xml.NewDecoder(r)
	var rows [][]string
	var row []string
	var cellType, cellRef string
	var text strings.Builder
	inV, inIS, inRow := false, false, false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("xlsx: sheet: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				inRow, row = true, nil
			case "c":
				cellType, cellRef = "", ""
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "t":
						cellType = a.Value
					case "r":
						cellRef = a.Value
					}
				}
				text.Reset()
			case "v":
				inV = true
			case "is":
				inIS = true
			case "t":
				// text inside <is>; collected via CharData while inIS
			}
		case xml.CharData:
			if inV || inIS {
				text.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "is":
				inIS = false
			case "c":
				if !inRow {
					break
				}
				val := text.String()
				switch cellType {
				case "s":
					i, err := strconv.Atoi(strings.TrimSpace(val))
					if err != nil || i < 0 || i >= len(shared) {
						return nil, fmt.Errorf("xlsx: bad shared string index %q at %s", val, cellRef)
					}
					val = shared[i]
				case "b":
					val = map[string]string{"0": "false", "1": "true"}[strings.TrimSpace(val)]
				}
				col := columnIndex(cellRef)
				if col < 0 {
					col = len(row)
				}
				for len(row) <= col {
					row = append(row, "")
				}
				row[col] = val
			case "row":
				inRow = false
				rows = append(rows, row)
			}
		}
	}
	return rows, nil
}

// columnIndex turns "C7" into 2; -1 when the reference has no letters.
func columnIndex(ref string) int {
	n := 0
	seen := false
	for _, c := range ref {
		if c >= 'A' && c <= 'Z' {
			n = n*26 + int(c-'A') + 1
			seen = true
		} else {
			break
		}
	}
	if !seen {
		return -1
	}
	return n - 1
}
