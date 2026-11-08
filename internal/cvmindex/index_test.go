package cvmindex_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/cvmindex"
	"github.com/phbpx/didi/internal/types/civil"
)

// Two real rows from ipe_cia_aberta_2026 (ISO-8859-1 in the file; written
// here as Latin-1 bytes), plus one of another category.
const sampleCSV = "CNPJ_Companhia;Nome_Companhia;Codigo_CVM;Data_Referencia;Categoria;Tipo;Especie;Assunto;Data_Entrega;Tipo_Apresentacao;Protocolo_Entrega;Versao;Link_Download\r\n" +
	"00.000.000/0001-91;BANCO DO BRASIL S.A.;1023;2026-02-11;Relat\xf3rio Proventos;;;;2026-02-12;AP - Apresenta\xe7\xe3o;;1;https://www.rad.cvm.gov.br/ENET/frmDownloadDocumento.aspx?Tela=ext&descTipo=IPE&CodigoInstituicao=1&numProtocolo=1477025&numSequencia=1001731&numVersao=1\r\n" +
	"33.000.167/0001-01;PETROLEO BRASILEIRO S.A. - PETROBRAS;9512;2026-01-14;Relat\xf3rio Proventos;;;;2026-01-14;RE - Reapresenta\xe7\xe3o Espont\xe2nea;;3;https://www.rad.cvm.gov.br/ENET/frmDownloadDocumento.aspx?Tela=ext&descTipo=IPE&CodigoInstituicao=1&numProtocolo=1467104&numSequencia=990000&numVersao=3\r\n" +
	"33.000.167/0001-01;PETROLEO BRASILEIRO S.A. - PETROBRAS;9512;2026-01-14;Fato Relevante;;;Dividendos;2026-01-14;AP - Apresenta\xe7\xe3o;1467000;1;https://www.rad.cvm.gov.br/ENET/frmDownloadDocumento.aspx?numProtocolo=1467000&numVersao=1\r\n"

func TestReadIndexZip(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "ipe_cia_aberta_2026.zip")
	f, _ := os.Create(zp)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("ipe_cia_aberta_2026.csv")
	w.Write([]byte(sampleCSV))
	zw.Close()
	f.Close()

	rows, err := cvmindex.Read(zp)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	bb := rows[0]
	if bb.Company != "BANCO DO BRASIL S.A." || bb.Category != cvmindex.CategoryProventos || bb.Protocol != "1477025" || bb.Version != 1 || bb.Sequence != "1001731" {
		t.Errorf("row 0 = %+v", bb)
	}
	if bb.ReferenceDate != civil.Of(2026, 2, 11) || bb.DeliveryDate != civil.Of(2026, 2, 12) || bb.Presentation != "AP - Apresentação" {
		t.Errorf("row 0 dates/presentation = %+v", bb)
	}
	pb := rows[1]
	if pb.Protocol != "1467104" || pb.Version != 3 || pb.Presentation != "RE - Reapresentação Espontânea" {
		t.Errorf("row 1 = %+v", pb)
	}
	fr := rows[2]
	if fr.Protocol != "1467000" || fr.Subject != "Dividendos" || fr.Category != "Fato Relevante" {
		t.Errorf("row 2 = %+v", fr)
	}
	prov := cvmindex.Proventos(rows)
	if len(prov) != 2 {
		t.Errorf("proventos = %d", len(prov))
	}
}
