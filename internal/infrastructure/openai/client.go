package openai

import (
	"context"
	"strings"
	"time"

	"jo3qma.com/yahoo_auctions_bot/internal/domain/product"
	"jo3qma.com/yahoo_auctions_bot/internal/infrastructure/search"
	"jo3qma.com/yahoo_auctions_bot/internal/infrastructure/search/searxng"
)

// Client は OpenAI 互換 API で Extraction を行うクライアント。
type Client interface {
	Extract(ctx context.Context, in product.ExtractInput) (*product.Product, error)
}

// NewClient は OpenAI 互換 API を使用する Extraction クライアントを生成する。
func NewClient(apiKey string, opts Options) (Client, error) {
	opts = opts.Normalize()
	api, err := newAPIClient(apiKey, opts.BaseURL)
	if err != nil {
		return nil, err
	}
	api.lookupCache = search.NewLookupCache(opts.LookupCachePath, 0, 0)
	if url := strings.TrimSpace(opts.SearXNGURL); url != "" {
		api.searcher = searxng.NewClient(url, opts.SearchMaxResults, 15*time.Second)
		api.pageFetcher = search.NewPageFetcher(10 * time.Second)
		api.searchFetchPages = opts.SearchFetchPages
	}
	return newSession(api, opts), nil
}

// NewTestClient は apiClient を注入する（テスト用）。
func NewTestClient(api *apiClient, opts Options) Client {
	return newSession(api, opts.Normalize())
}
