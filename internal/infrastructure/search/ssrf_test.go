package search

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func Test_validateFetchURL_blocksPrivateSchemesAndHosts(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		raw string
	}{
		{"file:///etc/passwd"},
		{"http://127.0.0.1:1/"},
		{"http://169.254.169.254/latest/meta-data/"},
		{"http://10.0.0.1/"},
		{"http://192.168.1.1/"},
		{"http://100.64.0.1/"},
		{"http://rqlite:4001/"},
	}
	for _, tc := range cases {
		if _, err := validateFetchURL(ctx, tc.raw, false); err == nil {
			t.Fatalf("expected block for %q", tc.raw)
		}
	}
}

func Test_validateFetchURL_blocksHostnameResolvingToPrivate(t *testing.T) {
	// example.com はテスト環境では解決しない想定だが、明示的に private IP へマップする。
	restore := stubHosts(map[string][]string{
		"evil.internal": {"10.0.0.5"},
	})
	defer restore()

	if _, err := validateFetchURL(context.Background(), "http://evil.internal/", false); err == nil {
		t.Fatal("expected private resolution block")
	}
}

func Test_PageFetcher_blocksRedirectToPrivate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.0.0.1/secret", http.StatusFound)
	}))
	defer srv.Close()

	f := NewPageFetcherForTest(0) // 初跳は 127.0.0.1（テスト用許可）、リダイレクト先は拒否
	_, err := f.fetchOne(context.Background(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("expected redirect block, got %v", err)
	}
}

func Test_PageFetcher_allowsPublicWithTestHook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body><p>hello</p></body></html>"))
	}))
	defer srv.Close()

	f := NewPageFetcherForTest(0)
	text, err := f.fetchOne(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "hello") {
		t.Fatalf("%q", text)
	}
}

func Test_PageFetcher_blocksNonHTMLContentType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	f := NewPageFetcherForTest(0)
	_, err := f.fetchOne(context.Background(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "content type") {
		t.Fatalf("got %v", err)
	}
}

func stubHosts(m map[string][]string) func() {
	orig := resolverLookupIPAddr
	resolverLookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		if ips, ok := m[host]; ok {
			out := make([]net.IPAddr, 0, len(ips))
			for _, s := range ips {
				ip := net.ParseIP(s)
				if ip == nil {
					return nil, fmt.Errorf("bad test ip %q", s)
				}
				out = append(out, net.IPAddr{IP: ip})
			}
			return out, nil
		}
		return orig(ctx, host)
	}
	return func() { resolverLookupIPAddr = orig }
}