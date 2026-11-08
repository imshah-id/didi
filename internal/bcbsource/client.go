// Package bcbsource fetches time series from the Banco Central do Brasil
// SGS open-data API (PRD-F9 RF-25). Opt-in, sequential, identified by
// User-Agent, like the other source packages. The API returns
// [{"data":"dd/mm/yyyy","valor":"0.050788"}, ...].
package bcbsource

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/phbpx/didi/internal/types/civil"
)

// SGSBaseURL is the series endpoint; %d is the series code.
const SGSBaseURL = "https://api.bcb.gov.br/dados/serie/bcdata.sgs.%d/dados"

// Series codes.
const (
	CodeCDI   = 12  // daily CDI rate, percent per day
	CodeSelic = 11  // daily Selic rate, percent per day
	CodeIPCA  = 433 // monthly IPCA, percent per month
)

// Point is one observation as published (value kept as text).
type Point struct {
	Date  civil.Date
	Value string
}

// Client fetches series.
type Client struct {
	BaseURL   string
	HTTP      *http.Client
	UserAgent string
	Pause     time.Duration
	requests  int
}

// New returns a Client with conservative defaults.
func New(version string) *Client {
	return &Client{
		BaseURL:   SGSBaseURL,
		HTTP:      &http.Client{Timeout: 2 * time.Minute},
		UserAgent: "didi/" + version + " (personal historical-quotes base)",
		Pause:     500 * time.Millisecond,
	}
}

// Fetch downloads the points of a series in [from, to] (inclusive, both
// required by the API). It returns the parsed points and the raw payload,
// so the caller can hash and preserve it.
func (c *Client) Fetch(ctx context.Context, code int, from, to civil.Date) ([]Point, []byte, error) {
	if c.requests > 0 && c.Pause > 0 {
		select {
		case <-time.After(c.Pause):
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	c.requests++
	url := fmt.Sprintf(c.BaseURL, code) + fmt.Sprintf("?formato=json&dataInicial=%02d/%02d/%04d&dataFinal=%02d/%02d/%04d",
		from.Day, int(from.Month), from.Year, to.Day, int(to.Month), to.Year)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("bcbsource: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("bcbsource: series %d: HTTP %s: %.200s", code, resp.Status, raw)
	}
	pts, err := Parse(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("bcbsource: series %d: %w", code, err)
	}
	return pts, raw, nil
}

// Parse decodes the SGS JSON payload.
func Parse(raw []byte) ([]Point, error) {
	var rows []struct {
		Data  string `json:"data"`
		Valor string `json:"valor"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	out := make([]Point, 0, len(rows))
	for _, r := range rows {
		if len(r.Data) != 10 {
			return nil, fmt.Errorf("bad date %q", r.Data)
		}
		d, err := civil.Parse(r.Data[6:10] + "-" + r.Data[3:5] + "-" + r.Data[0:2])
		if err != nil {
			return nil, err
		}
		out = append(out, Point{Date: d, Value: r.Valor})
	}
	return out, nil
}
