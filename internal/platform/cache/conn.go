// Package cache holds everything that uses Redis: a read cache, a rate limiter and a
// pub/sub bus. Redis is never the source of truth (rule GO23), so each of them keeps
// working when Redis is down or not configured (rule GO25):
//
//   - Cache: a Redis failure is a cache miss, so the caller reads from Postgres.
//   - Limiter: falls back to an in-memory limiter (per process).
//   - Bus: falls back to in-process delivery; messages are hints, never data.
//
// A failed Redis call opens a short circuit (downFor) so a dead Redis costs each
// request nothing instead of a dial timeout.
package cache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// downFor is how long Redis is skipped after a failure.
var downFor = 5 * time.Second

// Conn is a Redis connection shared by Cache, Limiter and Bus. A Conn built from an
// empty URL has no Redis: everything runs in memory (fine for one instance only).
type Conn struct {
	rdb    *redis.Client
	log    *slog.Logger
	prefix string
	// downUntil is a unix-nano time before which Redis is not tried.
	downUntil atomic.Int64
}

// Open parses url and returns a Conn. It does not fail when Redis is unreachable:
// the app must start without it. prefix namespaces every key, e.g. "fs:".
func Open(ctx context.Context, url, prefix string, log *slog.Logger) (*Conn, error) {
	c := &Conn{log: log, prefix: prefix}
	if url == "" {
		log.Info("redis not configured, using in-memory cache, rate limit and pub/sub")
		return c, nil
	}
	opt, err := redis.ParseURL(url)
	if err != nil {
		// Never echo the URL: it may hold the password.
		return nil, errors.New("cache: invalid REDIS_URL")
	}
	// Short timeouts: Redis answers in under a millisecond, and a slow Redis must
	// never make a request slower than reading Postgres directly.
	opt.DialTimeout = 2 * time.Second
	opt.ReadTimeout = 500 * time.Millisecond
	opt.WriteTimeout = 500 * time.Millisecond
	opt.PoolTimeout = time.Second
	opt.MaxRetries = 1
	c.rdb = redis.NewClient(opt)

	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := c.rdb.Ping(pingCtx).Err(); err != nil {
		c.failed(err)
	} else {
		log.Info("redis connected")
	}
	return c, nil
}

// Close closes the Redis client.
func (c *Conn) Close() error {
	if c.rdb == nil {
		return nil
	}
	return c.rdb.Close()
}

// Ping reports whether Redis answers, for readiness details. A Conn without Redis is fine.
func (c *Conn) Ping(ctx context.Context) error {
	if c.rdb == nil {
		return nil
	}
	return c.rdb.Ping(ctx).Err()
}

// usable reports whether Redis is configured and not in its down window.
func (c *Conn) usable() bool {
	return c.rdb != nil && time.Now().UnixNano() >= c.downUntil.Load()
}

// failed records a Redis error. redis.Nil (key missing) and caller cancellations are
// not failures of Redis.
func (c *Conn) failed(err error) {
	if err == nil || errors.Is(err, redis.Nil) || errors.Is(err, context.Canceled) {
		return
	}
	until := time.Now().Add(downFor).UnixNano()
	// Log once per outage, not once per request.
	if old := c.downUntil.Swap(until); old < time.Now().UnixNano() {
		c.log.Warn("redis unavailable, using fallback", "err", err, "retry_in", downFor)
	}
}

func (c *Conn) key(parts ...string) string {
	k := c.prefix
	for i, p := range parts {
		if i > 0 {
			k += ":"
		}
		k += p
	}
	return k
}

// errNoRedis is returned internally when Redis is skipped.
var errNoRedis = fmt.Errorf("cache: redis not usable")
