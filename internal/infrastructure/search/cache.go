package search

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const defaultCacheTTL = 30 * 24 * time.Hour

// LookupCache は lookup_spec 結果を query+field_key でキャッシュする。
// プロセス内 LRU に加え、LOOKUP_CACHE_PATH が設定されていれば JSON ファイルにも永続化する。
// Watch 用の rqlite は用途が異なるため、ここでは軽量なファイルキャッシュを採用している。
type LookupCache struct {
	mu       sync.Mutex
	entries  map[string]cacheEntry
	filePath string
	ttl      time.Duration
	maxItems int
}

type cacheEntry struct {
	Summary   string    `json:"summary"`
	ExpiresAt time.Time `json:"expires_at"`
}

// NewLookupCache はキャッシュを生成する。filePath が空ならメモリのみ。
func NewLookupCache(filePath string, ttl time.Duration, maxItems int) *LookupCache {
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}
	if maxItems <= 0 {
		maxItems = 2048
	}
	c := &LookupCache{
		entries:  make(map[string]cacheEntry),
		filePath: strings.TrimSpace(filePath),
		ttl:      ttl,
		maxItems: maxItems,
	}
	if c.filePath != "" {
		_ = c.loadFromFile()
	}
	return c
}

// CacheKey は正規化した query と field_key からキーを作る。
func CacheKey(query, fieldKey string) string {
	return NormalizeQuery(query) + "|" + strings.TrimSpace(fieldKey)
}

// NormalizeQuery はキャッシュキー用にクエリを正規化する。
func NormalizeQuery(q string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(q)), " "))
}

// Get はキャッシュヒット時に summary を返す。
func (c *LookupCache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return "", false
	}
	if time.Now().After(e.ExpiresAt) {
		delete(c.entries, key)
		return "", false
	}
	return e.Summary, true
}

// Set は summary を TTL 付きで保存する。
func (c *LookupCache) Set(key, summary string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= c.maxItems {
		c.evictOneLocked()
	}
	c.entries[key] = cacheEntry{
		Summary:   summary,
		ExpiresAt: time.Now().Add(c.ttl),
	}
	if c.filePath != "" {
		_ = c.saveToFileLocked()
	}
}

func (c *LookupCache) evictOneLocked() {
	var oldestKey string
	var oldest time.Time
	for k, v := range c.entries {
		if oldestKey == "" || v.ExpiresAt.Before(oldest) {
			oldestKey = k
			oldest = v.ExpiresAt
		}
	}
	if oldestKey != "" {
		delete(c.entries, oldestKey)
	}
}

func (c *LookupCache) loadFromFile() error {
	raw, err := os.ReadFile(c.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var disk map[string]cacheEntry
	if err := json.Unmarshal(raw, &disk); err != nil {
		return err
	}
	now := time.Now()
	for k, e := range disk {
		if now.Before(e.ExpiresAt) {
			c.entries[k] = e
		}
	}
	return nil
}

func (c *LookupCache) saveToFileLocked() error {
	if err := os.MkdirAll(filepath.Dir(c.filePath), 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(c.entries)
	if err != nil {
		return err
	}
	return os.WriteFile(c.filePath, raw, 0o644)
}