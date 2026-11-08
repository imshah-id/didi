// Package cvmindex reads the CVM IPE index (ipe_cia_aberta_AAAA.zip): the
// catalogue of periodic and eventual documents filed by listed companies.
// It has no network access; see internal/cvmsource for downloads.
package cvmindex

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/phbpx/didi/internal/types/civil"
)

// CategoryProventos is the IPE category of the Formulário de Proventos.
const CategoryProventos = "Relatório Proventos"

// Row is one line of the index.
type Row struct {
	CNPJ          string
	Company       string
	CVMCode       string
	ReferenceDate civil.Date
	Category      string
	Type          string
	Species       string
	Subject       string
	DeliveryDate  civil.Date
	Presentation  string // "AP - Apresentação" | "RE - Reapresentação Espontânea" ...
	Link          string
	// Protocol, Version and Sequence identify the document at the CVM. The
	// Protocolo_Entrega column is empty for Relatório Proventos rows, so
	// they are taken from the download link (numProtocolo, numVersao,
	// numSequencia), falling back to the columns.
	Protocol string
	Version  int
	Sequence string
}

// Read parses the CSV inside the index ZIP. The CSV is ISO-8859-1 with ';'
// separators and a header line.
func Read(zipPath string) ([]Row, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("cvmindex: %s: %w", zipPath, err)
	}
	defer zr.Close()
	var entry *zip.File
	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), ".csv") {
			entry = f
			break
		}
	}
	if entry == nil {
		return nil, fmt.Errorf("cvmindex: %s: no CSV inside", zipPath)
	}
	rc, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return ReadCSV(rc)
}

// ReadCSV parses index rows from an ISO-8859-1 CSV stream.
func ReadCSV(r io.Reader) ([]Row, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	cr := csv.NewReader(strings.NewReader(latin1(raw)))
	cr.Comma = ';'
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	records, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("cvmindex: csv: %w", err)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("cvmindex: empty csv")
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.TrimSpace(h)] = i
	}
	for _, need := range []string{"CNPJ_Companhia", "Nome_Companhia", "Categoria", "Data_Entrega", "Versao", "Link_Download"} {
		if _, ok := col[need]; !ok {
			return nil, fmt.Errorf("cvmindex: column %q missing (header: %v)", need, records[0])
		}
	}
	get := func(rec []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	rows := make([]Row, 0, len(records)-1)
	for _, rec := range records[1:] {
		row := Row{
			CNPJ: get(rec, "CNPJ_Companhia"), Company: get(rec, "Nome_Companhia"), CVMCode: get(rec, "Codigo_CVM"),
			Category: get(rec, "Categoria"), Type: get(rec, "Tipo"), Species: get(rec, "Especie"), Subject: get(rec, "Assunto"),
			Presentation: get(rec, "Tipo_Apresentacao"), Link: get(rec, "Link_Download"),
			Protocol: get(rec, "Protocolo_Entrega"),
		}
		row.ReferenceDate, _ = civil.Parse(get(rec, "Data_Referencia"))
		row.DeliveryDate, _ = civil.Parse(get(rec, "Data_Entrega"))
		row.Version, _ = strconv.Atoi(get(rec, "Versao"))
		if u, err := url.Parse(row.Link); err == nil {
			q := u.Query()
			if p := q.Get("numProtocolo"); p != "" {
				row.Protocol = p
			}
			if v, err := strconv.Atoi(q.Get("numVersao")); err == nil && v > 0 {
				row.Version = v
			}
			row.Sequence = q.Get("numSequencia")
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// Proventos filters the rows of the Formulário de Proventos category.
func Proventos(rows []Row) []Row {
	var out []Row
	for _, r := range rows {
		if r.Category == CategoryProventos && r.Protocol != "" {
			out = append(out, r)
		}
	}
	return out
}

func latin1(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b))
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return sb.String()
}
