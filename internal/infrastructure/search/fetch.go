package search

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	defaultFetchTimeout   = 10 * time.Second
	defaultMaxPageBytes   = 512 << 10 // 512 KiB
	defaultMaxTextPerPage = 4000
	defaultMaxEvidence    = 12000
)

// PageFetcher は検索結果 URL から本文テキストを取得する。
// 検索結果 URL は信頼できないため、SSRF 対策（スキーム制限・名前解決時の禁止アドレス・リダイレクト再検証）を行う。
type PageFetcher struct {
	httpClient       *http.Client
	maxBytes         int64
	maxTextPerPage   int
	maxEvidence      int
	permitLoopback   bool
}

// NewPageFetcher は本番用 PageFetcher を生成する（ループバック/プライベート宛先は拒否）。
func NewPageFetcher(timeout time.Duration) *PageFetcher {
	return newPageFetcher(timeout, false)
}

// NewPageFetcherForTest は httptest 等の 127.0.0.1 向け取得を許可する（テスト専用）。
func NewPageFetcherForTest(timeout time.Duration) *PageFetcher {
	return newPageFetcher(timeout, true)
}

func newPageFetcher(timeout time.Duration, permitLoopback bool) *PageFetcher {
	if timeout <= 0 {
		timeout = defaultFetchTimeout
	}
	return &PageFetcher{
		httpClient:       newSafeHTTPClient(timeout, permitLoopback),
		maxBytes:         defaultMaxPageBytes,
		maxTextPerPage:   defaultMaxTextPerPage,
		maxEvidence:      defaultMaxEvidence,
		permitLoopback:   permitLoopback,
	}
}

// FetchPages は先頭 len(urls) 件（呼び出し側で制限）の URL からテキストを取得する。
func (f *PageFetcher) FetchPages(ctx context.Context, urls []string) []FetchedPage {
	out := make([]FetchedPage, 0, len(urls))
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		text, err := f.fetchOne(ctx, u)
		out = append(out, FetchedPage{URL: u, Text: text, Err: err})
	}
	return out
}

// FetchedPage は 1 ページ分の取得結果。
type FetchedPage struct {
	URL  string
	Text string
	Err  error
}

func (f *PageFetcher) fetchOne(ctx context.Context, pageURL string) (string, error) {
	if _, err := validateFetchURL(ctx, pageURL, f.permitLoopback); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "yahuoku_bot/1.0 (+lookup_spec)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain")

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch page: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("fetch status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !isAllowedContentType(ct) {
		return "", fmt.Errorf("blocked: content type %q", ct)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBytes))
	if err != nil {
		return "", err
	}
	text := htmlToPlainText(raw)
	text = truncateRunes(text, f.maxTextPerPage)
	return text, nil
}

// BuildEvidence はスニペットと取得本文から lookup 用エビデンス文字列を組み立てる。
func BuildEvidence(results []Result, pages []FetchedPage) string {
	var b strings.Builder
	for _, r := range results {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("### ")
		b.WriteString(r.Title)
		b.WriteString("\nURL: ")
		b.WriteString(r.URL)
		if r.Snippet != "" {
			b.WriteString("\nSnippet: ")
			b.WriteString(r.Snippet)
		}
	}
	for _, p := range pages {
		if p.Err != nil || strings.TrimSpace(p.Text) == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("\n--- Page: ")
		b.WriteString(p.URL)
		b.WriteString("\n")
		b.WriteString(p.Text)
	}
	return truncateRunes(b.String(), defaultMaxEvidence)
}

func htmlToPlainText(raw []byte) string {
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			s := strings.TrimSpace(n.Data)
			if s != "" {
				if b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(s)
			}
		}
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript") {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode && blockTags[n.Data] && b.Len() > 0 {
			b.WriteByte('\n')
		}
	}
	walk(doc)
	return collapseWhitespace(b.String())
}

var blockTags = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "tr": true, "section": true, "article": true,
}

func collapseWhitespace(s string) string {
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	n := 0
	for _, r := range s {
		if n >= max {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}