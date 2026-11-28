package openai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jo3qma.com/yahoo_auctions_bot/internal/domain/product"
	"jo3qma.com/yahoo_auctions_bot/internal/infrastructure/search"
)

func Test_runLookupSpec_respects_limit(t *testing.T) {
	count := 1
	notes := []string{}
	fr := runLookupSpec(context.Background(), &apiClient{}, Options{MaxSearchCalls: 1}.Normalize(), toolCall{
		Function: toolCallFunction{Name: "lookup_spec", Arguments: `{"query":"test","field_key":"model"}`},
	}, &count, &notes)
	if fr["error"] != "search limit reached" {
		t.Fatalf("%v", fr)
	}
}

func Test_runLookupSpec_does_not_increment_on_failure(t *testing.T) {
	api := &apiClient{}
	api.stubLookup = func(context.Context, string) (string, error) {
		return "", errors.New("search failed")
	}

	count := 0
	notes := []string{}
	fr := runLookupSpec(context.Background(), api, Options{MaxSearchCalls: 3}.Normalize(), toolCall{
		Function: toolCallFunction{Name: "lookup_spec", Arguments: `{"query":"test","field_key":"model"}`},
	}, &count, &notes)
	if fr["error"] == nil {
		t.Fatalf("expected error response, got %v", fr)
	}
	if count != 0 {
		t.Fatalf("expected count 0 on failure, got %d", count)
	}
}

func Test_runLookupSpec_success(t *testing.T) {
	api := &apiClient{}
	api.stubLookup = func(_ context.Context, q string) (string, error) {
		return "summary for " + q, nil
	}

	count := 0
	notes := []string{}
	fr := runLookupSpec(context.Background(), api, Options{MaxSearchCalls: 3}.Normalize(), toolCall{
		Function: toolCallFunction{Name: "lookup_spec", Arguments: `{"query":"Dell R740","field_key":"server_model"}`},
	}, &count, &notes)
	if fr["error"] != nil {
		t.Fatalf("%v", fr)
	}
	if count != 1 {
		t.Fatalf("count=%d", count)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "[server_model]") {
		t.Fatalf("notes=%v", notes)
	}
	if fr["field_key"] != "server_model" {
		t.Fatalf("%v", fr)
	}
}

type stubSearcher struct {
	results []search.Result
	err     error
}

func (s stubSearcher) Search(context.Context, string) ([]search.Result, error) {
	return s.results, s.err
}

func Test_runLookupSpec_cacheHit(t *testing.T) {
	api := &apiClient{lookupCache: search.NewLookupCache("", 0, 0)}
	key := search.CacheKey("Dell R740", "server_model")
	api.lookupCache.Set(key, "cached summary")

	count := 0
	notes := []string{}
	fr := runLookupSpec(context.Background(), api, Options{MaxSearchCalls: 3}.Normalize(), toolCall{
		Function: toolCallFunction{Name: "lookup_spec", Arguments: `{"query":"Dell R740","field_key":"server_model"}`},
	}, &count, &notes)
	if fr["cached"] != true || fr["summary"] != "cached summary" {
		t.Fatalf("%v", fr)
	}
	if count != 1 {
		t.Fatalf("count=%d", count)
	}
}

func Test_runLookupSpec_withSearXNG_stubbed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><body><p>2U rack server</p></body></html>"))
	}))
	defer srv.Close()

	api := &apiClient{
		searcher: stubSearcher{results: []search.Result{{
			Title: "R740", URL: srv.URL, Snippet: "Dell PowerEdge",
		}}},
		pageFetcher:      search.NewPageFetcherForTest(0),
		searchFetchPages: 1,
	}
	api.stubChat = func(_ context.Context, model string, _ []chatMessage, _ *chatConfig) (*chatResponse, error) {
		opts := Options{FastModel: "cheap", LookupModel: "cheap"}.Normalize()
		if model != opts.LookupModel {
			t.Fatalf("model=%s", model)
		}
		return &chatResponse{Choices: []chatChoice{{Message: chatMessage{
			Role: "assistant", Content: "まとめ https://example.com",
		}}}}, nil
	}

	count := 0
	notes := []string{}
	opts := Options{MaxSearchCalls: 3, FastModel: "cheap"}.Normalize()
	fr := runLookupSpec(context.Background(), api, opts, toolCall{
		Function: toolCallFunction{Name: "lookup_spec", Arguments: `{"query":"Dell R740","field_key":"server_model"}`},
	}, &count, &notes)
	if fr["error"] != nil {
		t.Fatalf("%v", fr)
	}
	if count != 1 || !strings.Contains(notes[0], "まとめ") {
		t.Fatalf("count=%d notes=%v", count, notes)
	}
}

func Test_runLookupSpec_fallbackWhenSearXNGFails(t *testing.T) {
	api := &apiClient{
		searcher:         stubSearcher{err: errors.New("searxng down")},
		pageFetcher:      search.NewPageFetcherForTest(0),
		searchFetchPages: 1,
	}
	var usedAgent bool
	agentModel := Options{AgentModel: "agent", FastModel: "cheap"}.Normalize().AgentModel
	api.stubChat = func(_ context.Context, model string, _ []chatMessage, _ *chatConfig) (*chatResponse, error) {
		if model == agentModel {
			usedAgent = true
		}
		return &chatResponse{Choices: []chatChoice{{Message: chatMessage{
			Role: "assistant", Content: "memory fallback",
		}}}}, nil
	}

	count := 0
	notes := []string{}
	opts := Options{MaxSearchCalls: 3, AgentModel: "agent", FastModel: "cheap"}.Normalize()
	fr := runLookupSpec(context.Background(), api, opts, toolCall{
		Function: toolCallFunction{Name: "lookup_spec", Arguments: `{"query":"Dell R740","field_key":"server_model"}`},
	}, &count, &notes)
	if fr["summary"] != "memory fallback" || !usedAgent {
		t.Fatalf("%v usedAgent=%v", fr, usedAgent)
	}
}

func Test_lookupSpecTool(t *testing.T) {
	tl := lookupSpecTool()
	if tl.Type != "function" || tl.Function.Name != "lookup_spec" {
		t.Fatalf("%+v", tl)
	}
	params := tl.Function.Parameters
	if params["type"] != "object" {
		t.Fatalf("params: %v", params)
	}
	if props, ok := params["properties"].(map[string]any); !ok || props["query"] == nil || props["field_key"] == nil {
		t.Fatalf("properties: %v", params)
	}
	required, ok := params["required"].([]string)
	if !ok || len(required) != 2 {
		t.Fatalf("required: %v", params)
	}
}

func Test_parseAgentFieldsJSON(t *testing.T) {
	got, err := parseAgentFieldsJSON(`{"fields":[{"key":"server_model","value":"R740"}],"done":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if !bool(got.Done) || len(got.Fields) != 1 || got.Fields[0].Value != "R740" {
		t.Fatalf("%+v", got)
	}
}

func Test_productMirror_toProduct(t *testing.T) {
	m := newProductMirror()
	m.applyStage1(&stage1Result{
		Category:  "server",
		Condition: "中古",
		Fields:    []product.Field{{Key: "server_model", Value: "R740"}},
	})
	pd := m.toProduct()
	if pd.Category != product.CategoryServer {
		t.Fatalf("%v", pd.Category)
	}
}
