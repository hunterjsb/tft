package analysis

import (
	"sync"
	"time"
)

// ttlMap is a concurrency-safe map whose entries expire.
type ttlMap[V any] struct {
	mu      sync.Mutex
	ttl     time.Duration
	entries map[string]ttlEntry[V]
	sweepAt time.Time
}

type ttlEntry[V any] struct {
	value   V
	expires time.Time
}

func newTTLMap[V any](ttl time.Duration) *ttlMap[V] {
	return &ttlMap[V]{ttl: ttl, entries: make(map[string]ttlEntry[V])}
}

func (t *ttlMap[V]) get(key string) (V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	entry, ok := t.entries[key]
	if !ok || time.Now().After(entry.expires) {
		var zero V
		return zero, false
	}
	return entry.value, true
}

func (t *ttlMap[V]) set(key string, value V) {
	now := time.Now()
	t.mu.Lock()
	defer t.mu.Unlock()

	// Nothing else evicts, so sweep once per TTL to bound memory.
	if now.After(t.sweepAt) {
		for k, entry := range t.entries {
			if now.After(entry.expires) {
				delete(t.entries, k)
			}
		}
		t.sweepAt = now.Add(t.ttl)
	}
	t.entries[key] = ttlEntry[V]{value: value, expires: now.Add(t.ttl)}
}
