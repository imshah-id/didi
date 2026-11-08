package ingest

import (
	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/types/dec"
)

// Values are the persisted, comparable fields of an observation. Two
// observations with the same identity are duplicates when their Values are
// equal and a conflict otherwise. The JSON form is what conflicts store.
type Values struct {
	NomRes string    `json:"nomres"`
	Especi string    `json:"especi"`
	ModRef string    `json:"modref"`
	FatCot int64     `json:"fatcot"`
	CodIsi string    `json:"codisi"`
	DisMes string    `json:"dismes"`
	PreAbe dec.Cents `json:"preabe"`
	PreMax dec.Cents `json:"premax"`
	PreMin dec.Cents `json:"premin"`
	PreMed dec.Cents `json:"premed"`
	PreUlt dec.Cents `json:"preult"`
	PreOfc dec.Cents `json:"preofc"`
	PreOfv dec.Cents `json:"preofv"`
	TotNeg int64     `json:"totneg"`
	QuaTot int64     `json:"quatot"`
	VolTot dec.Cents `json:"voltot"`
}

// valueColumns lists the columns of Values in schema order. Keep in sync with
// schema.sql and the json_object expressions in SQL.
var valueColumns = []string{
	"nomres", "especi", "modref", "fatcot", "codisi", "dismes",
	"preabe", "premax", "premin", "premed", "preult", "preofc", "preofv",
	"totneg", "quatot", "voltot",
}

func valuesOf(q *cotahist.Quote) Values {
	return Values{
		NomRes: q.NomRes, Especi: q.Especi, ModRef: q.ModRef, FatCot: q.FatCot,
		CodIsi: q.CodIsi, DisMes: q.DisMes,
		PreAbe: q.PreAbe, PreMax: q.PreMax, PreMin: q.PreMin, PreMed: q.PreMed,
		PreUlt: q.PreUlt, PreOfc: q.PreOfc, PreOfv: q.PreOfv,
		TotNeg: q.TotNeg, QuaTot: q.QuaTot, VolTot: q.VolTot,
	}
}

func (v Values) args() []any {
	return []any{
		v.NomRes, v.Especi, v.ModRef, v.FatCot, v.CodIsi, v.DisMes,
		int64(v.PreAbe), int64(v.PreMax), int64(v.PreMin), int64(v.PreMed),
		int64(v.PreUlt), int64(v.PreOfc), int64(v.PreOfv),
		v.TotNeg, v.QuaTot, int64(v.VolTot),
	}
}
