package bcbsource_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phbpx/didi/internal/bcbsource"
	"github.com/phbpx/didi/internal/types/civil"
)

func TestFetchAndParse(t *testing.T) {
	var gotPath, gotQuery, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotUA = r.URL.Path, r.URL.RawQuery, r.Header.Get("User-Agent")
		if strings.Contains(r.URL.Path, "sgs.999") {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"no such series"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[{"data":"04/01/2021","valor":"0.007469"},{"data":"05/01/2021","valor":"0.007469"}]`))
	}))
	defer srv.Close()

	c := bcbsource.New("test")
	c.BaseURL = srv.URL + "/dados/serie/bcdata.sgs.%d/dados"
	c.Pause = 0
	pts, raw, err := c.Fetch(context.Background(), bcbsource.CodeCDI, civil.Of(2021, 1, 4), civil.Of(2021, 1, 5))
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/dados/serie/bcdata.sgs.12/dados" || gotQuery != "formato=json&dataInicial=04/01/2021&dataFinal=05/01/2021" || !strings.HasPrefix(gotUA, "didi/") {
		t.Errorf("request: %s ? %s ua=%s", gotPath, gotQuery, gotUA)
	}
	if len(pts) != 2 || pts[0].Date != civil.Of(2021, 1, 4) || pts[0].Value != "0.007469" || len(raw) == 0 {
		t.Errorf("points: %+v raw=%d", pts, len(raw))
	}
	if _, _, err := c.Fetch(context.Background(), 999, civil.Of(2021, 1, 4), civil.Of(2021, 1, 5)); err == nil {
		t.Error("404 should be an error")
	}
	if _, err := bcbsource.Parse([]byte(`[{"data":"2021-01-04","valor":"1"}]`)); err == nil {
		t.Error("bad date format accepted")
	}
}
