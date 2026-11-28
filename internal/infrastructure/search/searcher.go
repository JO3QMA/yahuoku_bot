package search

import "context"

// Result は検索ヒット 1 件を表す。
type Result struct {
	Title   string
	URL     string
	Snippet string
}

// Searcher は Web 検索を行う。
type Searcher interface {
	Search(ctx context.Context, query string) ([]Result, error)
}