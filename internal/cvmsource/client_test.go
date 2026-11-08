package cvmsource_test

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/phbpx/didi/internal/cvmsource"
)

func TestFetchIndexAndDocuments(t *testing.T) {
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("ipe_cia_aberta_2026.csv")
	w.Write([]byte("CNPJ_Companhia;Nome_Companhia\r\n"))
	zw.Close()

	var flaky int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ipe/ipe_cia_aberta_2026.zip":
			w.Write(zbuf.Bytes())
		case "/doc/ok":
			w.Header().Set("Content-Type", "text/html") // like the real server
			w.Write([]byte("%PDF-1.4\nfake"))
		case "/doc/flaky":
			// HTML twice, then the PDF.
			if atomic.AddInt32(&flaky, 1) < 3 {
				w.Write([]byte("<!DOCTYPE html><html>erro</html>"))
				return
			}
			w.Write([]byte("%PDF-1.7\nfinally"))
		case "/doc/html":
			w.Write([]byte("<html>always html</html>"))
		case "/doc/missing":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	c := cvmsource.New("test")
	c.IPEBaseURL = srv.URL + "/ipe/"
	c.Pause = 0
	dir := t.TempDir()
	ctx := context.Background()

	p, err := c.FetchIPEIndex(ctx, 2026, dir)
	if err != nil || p != filepath.Join(dir, "ipe_cia_aberta_2026.zip") {
		t.Fatalf("index: %v %v", p, err)
	}
	if st, _ := os.Stat(p); st == nil || st.Size() != int64(zbuf.Len()) {
		t.Error("index not written whole")
	}

	dst := filepath.Join(dir, "a.pdf")
	if found, err := c.FetchDocument(ctx, srv.URL+"/doc/ok", dst); err != nil || !found {
		t.Fatalf("ok: %v %v", found, err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "%PDF-1.4\nfake" {
		t.Errorf("content %q", b)
	}
	if found, err := c.FetchDocument(ctx, srv.URL+"/doc/flaky", filepath.Join(dir, "b.pdf")); err != nil || !found {
		t.Errorf("flaky: found=%v err=%v (retries should recover)", found, err)
	}
	if found, err := c.FetchDocument(ctx, srv.URL+"/doc/html", filepath.Join(dir, "c.pdf")); err != nil || found {
		t.Errorf("html: found=%v err=%v", found, err)
	}
	if found, err := c.FetchDocument(ctx, srv.URL+"/doc/missing", filepath.Join(dir, "d.pdf")); err != nil || found {
		t.Errorf("404: found=%v err=%v", found, err)
	}
	if _, err := c.FetchDocument(ctx, srv.URL+"/doc/boom", filepath.Join(dir, "e.pdf")); err == nil {
		t.Error("500 should be an error")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 { // index, a.pdf, b.pdf
		t.Errorf("files in dir: %d", len(entries))
	}
}
