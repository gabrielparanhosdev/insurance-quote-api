package catalog

import (
	"sync"
	"time"
)

type cacheEntry[V any] struct {
	value     V
	expiresAt time.Time
}

type ttlCache[V any] struct {
	mu      sync.RWMutex
	ttl     time.Duration
	clone   func(V) V
	entries map[string]cacheEntry[V]
}

func newTTLCache[V any](ttl time.Duration, clone func(V) V) *ttlCache[V] {
	return &ttlCache[V]{ttl: ttl, clone: clone, entries: make(map[string]cacheEntry[V])}
}

func (c *ttlCache[V]) get(key string) (V, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, ok := c.entries[key]
	if !ok || !time.Now().Before(entry.expiresAt) {
		var zero V
		return zero, false
	}
	return c.clone(entry.value), true
}

func (c *ttlCache[V]) set(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.entries[key] = cacheEntry[V]{value: c.clone(value), expiresAt: time.Now().Add(c.ttl)}
}
