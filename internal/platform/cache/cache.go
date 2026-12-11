package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// MaxTTL bounds every entry (rule GO24): a missed invalidation (Redis down during a
// write) heals by itself within this time.
const MaxTTL = 24 * time.Hour

// Cache is a read cache. Every method treats a Redis failure as a miss.
type Cache struct {
	c     *Conn
	mem   *memCache // used only when Redis is not configured
	group singleflight.Group
}

// NewCache returns a cache on c.
func NewCache(c *Conn) *Cache {
	ca := &Cache{c: c}
	if c.rdb == nil {
		ca.mem = newMemCache(10_000)
	}
	return ca
}

// Get returns the value under key, and false on a miss or a Redis failure.
func (ca *Cache) Get(ctx context.Context, key string) ([]byte, bool) {
	if ca.mem != nil {
		return ca.mem.get(key)
	}
	if !ca.c.usable() {
		return nil, false
	}
	b, err := ca.c.rdb.Get(ctx, ca.c.key("c", key)).Bytes()
	if err != nil {
		ca.c.failed(err)
		return nil, false
	}
	return b, true
}

// Set stores val under key for ttl (at most MaxTTL). Failures are logged, not returned:
// the next read just misses.
func (ca *Cache) Set(ctx context.Context, key string, val []byte, ttl time.Duration) {
	ttl = clampTTL(ttl)
	if ca.mem != nil {
		ca.mem.set(key, val, ttl)
		return
	}
	if !ca.c.usable() {
		return
	}
	ca.c.failed(ca.c.rdb.Set(ctx, ca.c.key("c", key), val, ttl).Err())
}

// Delete invalidates keys. Call it after the DB write commits. It returns the error
// so a caller may retry; with Redis down the entries expire within their TTL anyway.
func (ca *Cache) Delete(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	if ca.mem != nil {
		for _, k := range keys {
			ca.mem.del(k)
		}
		return nil
	}
	if !ca.c.usable() {
		return errNoRedis
	}
	full := make([]string, len(keys))
	for i, k := range keys {
		full[i] = ca.c.key("c", k)
	}
	err := ca.c.rdb.Del(ctx, full...).Err()
	ca.c.failed(err)
	return err
}

// Remember returns the cached value of key, or calls load, caches its result for ttl
// and returns it. Concurrent misses on one key share a single load (no stampede).
// A load error is returned and nothing is cached.
func Remember[T any](ctx context.Context, ca *Cache, key string, ttl time.Duration, load func(ctx context.Context) (T, error)) (T, error) {
	var zero T
	if b, ok := ca.Get(ctx, key); ok {
		var v T
		if err := json.Unmarshal(b, &v); err == nil {
			return v, nil
		}
		// A value written by an older version of the type: reload and overwrite it.
	}

	v, err, _ := ca.group.Do(key, func() (any, error) {
		v, err := load(ctx)
		if err != nil {
			return nil, err
		}
		if b, err := json.Marshal(v); err == nil {
			ca.Set(ctx, key, b, ttl)
		}
		return v, nil
	})
	if err != nil {
		return zero, err
	}
	t, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("cache: key %q loaded as %T", key, v)
	}
	return t, nil
}

func clampTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 || ttl > MaxTTL {
		return MaxTTL
	}
	return ttl
}

// memCache is a bounded in-process map with expiry, for running without Redis.
type memCache struct {
	mu  sync.Mutex
	max int
	m   map[string]memEntry
}

type memEntry struct {
	val []byte
	exp time.Time
}

func newMemCache(max int) *memCache {
	return &memCache{max: max, m: make(map[string]memEntry)}
}

func (m *memCache) get(key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.m[key]
	if !ok || time.Now().After(e.exp) {
		delete(m.m, key)
		return nil, false
	}
	return e.val, true
}

func (m *memCache) set(key string, val []byte, ttl time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.m) >= m.max {
		now := time.Now()
		for k, e := range m.m {
			if now.After(e.exp) {
				delete(m.m, k)
			}
		}
		// Still full: drop arbitrary entries (map order is random) to make room.
		for k := range m.m {
			if len(m.m) < m.max {
				break
			}
			delete(m.m, k)
		}
	}
	m.m[key] = memEntry{val: append([]byte(nil), val...), exp: time.Now().Add(ttl)}
}

func (m *memCache) del(key string) {
	m.mu.Lock()
	delete(m.m, key)
	m.mu.Unlock()
}
