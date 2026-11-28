package search

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLookupCache_hitMiss(t *testing.T) {
	c := NewLookupCache("", time.Minute, 10)
	key := CacheKey("  Dell R740  ", "server_model")
	if _, ok := c.Get(key); ok {
		t.Fatal("unexpected hit")
	}
	c.Set(key, "summary")
	got, ok := c.Get(key)
	if !ok || got != "summary" {
		t.Fatalf("ok=%v got=%q", ok, got)
	}
}

func TestLookupCache_persistsToFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cache.json")
	c1 := NewLookupCache(path, time.Hour, 10)
	key := CacheKey("Xeon", "cpu")
	c1.Set(key, "gold")

	c2 := NewLookupCache(path, time.Hour, 10)
	got, ok := c2.Get(key)
	if !ok || got != "gold" {
		t.Fatalf("ok=%v got=%q", ok, got)
	}
}

func TestNormalizeQuery(t *testing.T) {
	if NormalizeQuery("  ABC  def ") != "abc def" {
		t.Fatal()
	}
}