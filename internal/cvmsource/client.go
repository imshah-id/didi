// Package cvmsource downloads from the CVM Portal de Dados Abertos: the IPE
// index and the documents it links to. Besides internal/b3source it is the
// only package in Didi with network access. Requests are sequential, paced
// and identified by User-Agent; the portal's terms allow automated access
// and warn that the rate may be limited.
package cvmsource

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// IPEBaseURL serves ipe_cia_aberta_AAAA.zip.
const IPEBaseURL = "https://dados.cvm.gov.br/dados/CIA_ABERTA/DOC/IPE/DADOS/"

// FREBaseURL serves fre_cia_aberta_AAAA.zip.
const FREBaseURL = "https://dados.cvm.gov.br/dados/CIA_ABERTA/DOC/FRE/DADOS/"

// Client fetches files.
type Client struct {
	IPEBaseURL string
	FREBaseURL string
	HTTP       *http.Client
	UserAgent  string
	Pause      time.Duration
	// Retries is how many times a document download is repeated when the
	// server answers with something that is not a PDF (seen in practice:
	// an HTML page with HTTP 200, roughly one in three requests).
	Retries int

	requests int
}

// New returns a Client with conservative defaults.
func New(version string) *Client {
	return &Client{
		IPEBaseURL: IPEBaseURL,
		FREBaseURL: FREBaseURL,
		// rad.cvm.gov.br answers the document page (HTML) instead of the PDF
		// far more often on reused connections and with compressed
		// responses (measured 2026-11-08: 2/6 PDFs with keep-alive+gzip,
		// 5/6 with neither). One fresh connection per request, uncompressed.
		HTTP: &http.Client{
			Timeout:   5 * time.Minute,
			Transport: &http.Transport{DisableKeepAlives: true, DisableCompression: true},
		},
		UserAgent: "didi/" + version + " (personal historical-quotes base)",
		Pause:     800 * time.Millisecond,
		Retries:   4,
	}
}

// IPEIndexName is the index file for a year.
func IPEIndexName(year int) string { return fmt.Sprintf("ipe_cia_aberta_%d.zip", year) }

// FREName is the FRE bundle for a year.
func FREName(year int) string { return fmt.Sprintf("fre_cia_aberta_%d.zip", year) }

func (c *Client) pace(ctx context.Context) error {
	if c.requests > 0 && c.Pause > 0 {
		select {
		case <-time.After(c.Pause):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.requests++
	return nil
}

func (c *Client) get(ctx context.Context, url string) (*http.Response, error) {
	if err := c.pace(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept-Encoding", "identity")
	req.Close = true
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cvmsource: %s: %w", url, err)
	}
	return resp, nil
}

// FetchIPEIndex downloads the index for year into dir and returns its path.
// The index changes weekly, so it is always downloaded; the caller decides
// by content hash whether anything changed.
func (c *Client) FetchIPEIndex(ctx context.Context, year int, dir string) (string, error) {
	return c.fetchTo(ctx, c.IPEBaseURL+IPEIndexName(year), filepath.Join(dir, IPEIndexName(year)), func(b []byte) bool {
		return len(b) >= 4 && string(b[:2]) == "PK"
	})
}

// FetchFRE downloads the FRE bundle for year into dir.
func (c *Client) FetchFRE(ctx context.Context, year int, dir string) (string, error) {
	return c.fetchTo(ctx, c.FREBaseURL+FREName(year), filepath.Join(dir, FREName(year)), func(b []byte) bool {
		return len(b) >= 4 && string(b[:2]) == "PK"
	})
}

// FetchDocument downloads a document link to dst, accepting only a PDF
// payload (magic number %PDF). found=false means the server never returned
// a PDF within Retries attempts (HTTP 404, or persistent HTML answers).
func (c *Client) FetchDocument(ctx context.Context, link, dst string) (found bool, err error) {
	tries := c.Retries
	if tries < 1 {
		tries = 1
	}
	for i := 0; i < tries; i++ {
		resp, err := c.get(ctx, link)
		if err != nil {
			return false, err
		}
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			return false, nil
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return false, fmt.Errorf("cvmsource: %s: HTTP %s", link, resp.Status)
		}
		ok, err := writeIf(resp.Body, dst, func(b []byte) bool { return len(b) >= 4 && string(b[:4]) == "%PDF" })
		resp.Body.Close()
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func (c *Client) fetchTo(ctx context.Context, url, dst string, accept func([]byte) bool) (string, error) {
	resp, err := c.get(ctx, url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("cvmsource: %s: HTTP %s", url, resp.Status)
	}
	ok, err := writeIf(resp.Body, dst, accept)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("cvmsource: %s: unexpected payload (not a ZIP)", url)
	}
	return dst, nil
}

// writeIf streams body to dst atomically, but only keeps it when the first
// bytes satisfy accept.
func writeIf(body io.Reader, dst string, accept func([]byte) bool) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	head := make([]byte, 8)
	n, err := io.ReadFull(body, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return false, err
	}
	head = head[:n]
	if !accept(head) {
		io.Copy(io.Discard, body)
		return false, nil
	}
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return false, err
	}
	if _, err := f.Write(head); err != nil {
		f.Close()
		os.Remove(tmp)
		return false, err
	}
	if _, err := io.Copy(f, body); err != nil {
		f.Close()
		os.Remove(tmp)
		return false, err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return false, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return false, err
	}
	return true, nil
}
