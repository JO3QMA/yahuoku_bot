package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func Test_htmlToPlainText_stripsScript(t *testing.T) {
	raw := []byte(`<html><head><script>var x=1;</script></head><body><h1>Title</h1><p>Hello world</p></body></html>`)
	text := htmlToPlainText(raw)
	if strings.Contains(text, "var x") {
		t.Fatalf("script leaked: %q", text)
	}
	if !strings.Contains(text, "Hello world") {
		t.Fatalf("%q", text)
	}
}

func Test_truncateRunes(t *testing.T) {
	got := truncateRunes("あいうえお", 3)
	if got != "あいう…" {
		t.Fatalf("%q", got)
	}
}

func Test_PageFetcher_FetchPages(t *testing.T) {
	longBody := strings.Repeat("word ", 2000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><body><p>" + longBody + "</p></body></html>"))
	}))
	defer srv.Close()

	f := NewPageFetcherForTest(0)
	f.maxTextPerPage = 100
	pages := f.FetchPages(context.Background(), []string{srv.URL})
	if len(pages) != 1 || pages[0].Err != nil {
		t.Fatalf("%+v", pages)
	}
	if len([]rune(pages[0].Text)) > 101 {
		t.Fatalf("not truncated: runes=%d", len([]rune(pages[0].Text)))
	}
}

func Test_BuildEvidence_includesSnippetsAndURLs(t *testing.T) {
	ev := BuildEvidence([]Result{{Title: "T", URL: "https://a", Snippet: "snip"}}, nil)
	if !strings.Contains(ev, "https://a") || !strings.Contains(ev, "snip") {
		t.Fatalf("%q", ev)
	}
}