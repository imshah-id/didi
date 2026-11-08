package b3source_test

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/phbpx/didi/internal/b3source"
	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/cotahist/cotahisttest"
	"github.com/phbpx/didi/internal/types/civil"
)

func zipped(name string, data []byte) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.Create(name)
	w.Write(data)
	zw.Close()
	return b.Bytes()
}

func TestFetchDaily(t *testing.T) {
	d := civil.Of(2026, 11, 6)
	good := zipped("COTAHIST_D06112026.TXT", cotahisttest.Build("COTAHIST.2026", d, []cotahist.Quote{cotahisttest.Cash("PETR4", d, 1000)}))
	var agents []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agents = append(agents, r.Header.Get("User-Agent"))
		switch r.URL.Path {
		case "/COTAHIST_D06112026.ZIP":
			w.Write(good)
		case "/COTAHIST_D10112026.ZIP":
			w.WriteHeader(http.StatusNotFound)
		case "/COTAHIST_D11112026.ZIP":
			// B3 sometimes answers a missing file with a small HTML page and 200.
			w.Write([]byte("<html><body>Arquivo não encontrado</body></html>"))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := b3source.New("test")
	c.BaseURL = srv.URL + "/"
	c.Pause = 0
	dir := t.TempDir()
	ctx := context.Background()

	p, found, err := c.Fetch(ctx, d, dir)
	if err != nil || !found || p != filepath.Join(dir, "COTAHIST_D06112026.ZIP") {
		t.Fatalf("good: %v %v %v", p, found, err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	if _, found, err := c.Fetch(ctx, civil.Of(2026, 11, 10), dir); err != nil || found {
		t.Errorf("404: found=%v err=%v", found, err)
	}
	if _, found, err := c.Fetch(ctx, civil.Of(2026, 11, 11), dir); err != nil || found {
		t.Errorf("html 200: found=%v err=%v", found, err)
	}
	if _, _, err := c.Fetch(ctx, civil.Of(2026, 11, 12), dir); err == nil {
		t.Error("500 should be an error")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("leftover files: %d", len(entries))
	}
	for _, a := range agents {
		if a == "" || a[:5] != "didi/" {
			t.Errorf("user agent %q", a)
		}
	}
	if b3source.DailyName(civil.Of(2026, 3, 2)) != "COTAHIST_D02032026.ZIP" {
		t.Error(b3source.DailyName(civil.Of(2026, 3, 2)))
	}
}
