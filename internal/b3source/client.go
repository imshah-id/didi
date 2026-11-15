// Package b3source downloads COTAHIST files from B3's public historical
// series endpoint. It is one of the three packages in Didi that talk to the
// network (with cvmsource and bcbsource), each for one public source;
// it is opt-in (didi update --download), and it is meant for a single user
// keeping a personal base current: requests are sequential, identified by
// User-Agent, and paced.
//
// B3's web page states restrictions on automated collection; the user is
// responsible for using this within those terms (PRD §10).
package b3source

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/phbpx/didi/internal/cotahist"
	"github.com/phbpx/didi/internal/types/civil"
)

// DefaultBaseURL is where B3 serves COTAHIST_*.ZIP.
const DefaultBaseURL = "https://bvmf.bmfbovespa.com.br/InstDados/SerHist/"

// Client fetches files.
type Client struct {
	BaseURL   string
	HTTP      *http.Client
	UserAgent string
	// Pause is slept before every request after the first.
	Pause time.Duration

	requests int
}

// New returns a Client with conservative defaults.
func New(version string) *Client {
	return &Client{
		BaseURL:   DefaultBaseURL,
		HTTP:      &http.Client{Timeout: 5 * time.Minute},
		UserAgent: "didi/" + version + " (personal historical-quotes base)",
		Pause:     700 * time.Millisecond,
	}
}

// DailyName is the ZIP name for a trading day: COTAHIST_D02032026.ZIP.
func DailyName(d civil.Date) string {
	return fmt.Sprintf("COTAHIST_D%02d%02d%04d.ZIP", d.Day, int(d.Month), d.Year)
}

// Fetch downloads the daily file for d into dir. found=false means the
// server has no such file (holiday, or not published yet), which is normal.
func (c *Client) Fetch(ctx context.Context, d civil.Date, dir string) (path string, found bool, err error) {
	return c.FetchNamed(ctx, DailyName(d), dir)
}

// FetchNamed downloads BaseURL+name into dir/name, validating that the result
// is a readable COTAHIST archive before putting it in place.
func (c *Client) FetchNamed(ctx context.Context, name, dir string) (string, bool, error) {
	if c.requests > 0 && c.Pause > 0 {
		select {
		case <-time.After(c.Pause):
		case <-ctx.Done():
			return "", false, ctx.Err()
		}
	}
	c.requests++

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+name, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("b3source: %s: %w", name, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return "", false, nil
	case resp.StatusCode != http.StatusOK:
		return "", false, fmt.Errorf("b3source: %s: HTTP %s", name, resp.Status)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, err
	}
	dst := filepath.Join(dir, name)
	// Keep the extension: cotahist.Open picks ZIP vs TXT handling by it.
	ext := filepath.Ext(dst)
	tmp := strings.TrimSuffix(dst, ext) + ".part" + ext
	f, err := os.Create(tmp)
	if err != nil {
		return "", false, err
	}
	_, err = io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return "", false, fmt.Errorf("b3source: %s: %w", name, err)
	}
	// B3 answers some missing files with a small HTML page and HTTP 200;
	// only a readable COTAHIST archive counts as found.
	if !looksLikeCotahist(tmp) {
		os.Remove(tmp)
		return "", false, nil
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", false, err
	}
	return dst, true, nil
}

func looksLikeCotahist(path string) bool {
	src, err := cotahist.Open(path)
	if err != nil {
		return false
	}
	defer src.Close()
	_, err = cotahist.NewReader(src).Header()
	return err == nil
}
