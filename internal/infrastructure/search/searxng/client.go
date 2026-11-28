package searxng

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"jo3qma.com/yahoo_auctions_bot/internal/infrastructure/search"
)

// Client は SearXNG の JSON API クライアント。
type Client struct {
	baseURL    string
	httpClient *http.Client
	maxResults int
}

// NewClient は SearXNG クライアントを生成する。
func NewClient(baseURL string, maxResults int, timeout time.Duration) *Client {
	if maxResults <= 0 {
		maxResults = 3
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
		maxResults: maxResults,
	}
}

type jsonResponse struct {
	Results []struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Content string `json:"content"`
	} `json:"results"`
}

// Search は SearXNG で検索し、最大 maxResults 件を返す。
func (c *Client) Search(ctx context.Context, query string) ([]search.Result, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, fmt.Errorf("empty query")
	}
	u, err := url.Parse(c.baseURL + "/search")
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("q", q)
	params.Set("format", "json")
	params.Set("language", "ja")
	u.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("searxng request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read searxng response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("searxng status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed jsonResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode searxng json: %w", err)
	}

	out := make([]search.Result, 0, c.maxResults)
	for _, r := range parsed.Results {
		if len(out) >= c.maxResults {
			break
		}
		if strings.TrimSpace(r.URL) == "" {
			continue
		}
		out = append(out, search.Result{
			Title:   strings.TrimSpace(r.Title),
			URL:     strings.TrimSpace(r.URL),
			Snippet: strings.TrimSpace(r.Content),
		})
	}
	return out, nil
}