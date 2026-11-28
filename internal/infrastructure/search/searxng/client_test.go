package searxng

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient_Search_json(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "json" {
			t.Fatalf("format=%s", r.URL.Query().Get("format"))
		}
		if r.URL.Query().Get("language") != "ja" {
			t.Fatalf("language=%s", r.URL.Query().Get("language"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[
			{"title":"Dell R740","url":"https://example.com/r740","content":"2U rack"},
			{"title":"Extra","url":"https://example.com/x","content":"skip"}
		]}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, 1, 0)
	got, err := c.Search(context.Background(), "Dell R740")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].URL != "https://example.com/r740" {
		t.Fatalf("%+v", got)
	}
}

func TestClient_Search_errorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad"))
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL, 3, 0).Search(context.Background(), "q")
	if err == nil {
		t.Fatal("expected error")
	}
}