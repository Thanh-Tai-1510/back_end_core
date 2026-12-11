package cache

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limit allows Rate events per Per, with bursts up to Rate.
type Limit struct {
	Rate int
	Per  time.Duration
}

// Decision is the outcome of one Allow call.
type Decision struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration // > 0 only when not allowed
}

// Limiter is a GCRA rate limiter (a smooth token bucket). It is shared across api
// instances through Redis and falls back to a per-process limiter when Redis is down.
type Limiter struct {
	c   *Conn
	mem *memLimiter
	now func() time.Time
}

// NewLimiter returns a limiter on c.
func NewLimiter(c *Conn) *Limiter {
	return &Limiter{c: c, mem: newMemLimiter(), now: time.Now}
}

// gcraScript keeps one "theoretical arrival time" (tat, ms) per key.
// ARGV: now_ms, interval_ms (Per/Rate), burst_ms (Per). Returns {allowed, retry_ms, tat}.
var gcraScript = redis.NewScript(`
local now = tonumber(ARGV[1])
local interval = tonumber(ARGV[2])
local burst = tonumber(ARGV[3])
local tat = tonumber(redis.call('GET', KEYS[1]) or now)
if tat < now then tat = now end
local new_tat = tat + interval
if new_tat - burst > now then
  return {0, new_tat - burst - now, tat}
end
redis.call('SET', KEYS[1], new_tat, 'PX', new_tat - now)
return {1, 0, new_tat}
`)

// Allow records one event for key and says whether it is within lim.
func (l *Limiter) Allow(ctx context.Context, key string, lim Limit) Decision {
	if lim.Rate <= 0 || lim.Per <= 0 {
		return Decision{Allowed: true, Remaining: math.MaxInt32}
	}
	now := l.now()
	interval := lim.Per / time.Duration(lim.Rate)
	if l.c.usable() {
		res, err := gcraScript.Run(ctx, l.c.rdb, []string{l.c.key("rl", key)},
			now.UnixMilli(), interval.Milliseconds(), lim.Per.Milliseconds()).Int64Slice()
		if err == nil && len(res) == 3 {
			return decide(res[0] == 1, time.Duration(res[1])*time.Millisecond,
				time.Duration(res[2]-now.UnixMilli())*time.Millisecond, interval, lim)
		}
		l.c.failed(err)
	}
	return l.mem.allow(key, now, interval, lim)
}

func decide(allowed bool, retry, ahead, interval time.Duration, lim Limit) Decision {
	if !allowed {
		return Decision{RetryAfter: max(retry, time.Millisecond)}
	}
	// ahead = how far the bucket's tat is past now; each event uses one interval.
	remaining := int((lim.Per - ahead) / interval)
	return Decision{Allowed: true, Remaining: max(remaining, 0)}
}

// memLimiter is the same GCRA in process memory.
type memLimiter struct {
	mu    sync.Mutex
	tat   map[string]time.Time
	calls int
}

func newMemLimiter() *memLimiter {
	return &memLimiter{tat: make(map[string]time.Time)}
}

func (m *memLimiter) allow(key string, now time.Time, interval time.Duration, lim Limit) Decision {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Sweep stale keys now and then so the map cannot grow without bound.
	if m.calls++; m.calls%1024 == 0 {
		for k, t := range m.tat {
			if t.Before(now) {
				delete(m.tat, k)
			}
		}
	}

	tat := m.tat[key]
	if tat.Before(now) {
		tat = now
	}
	newTat := tat.Add(interval)
	if allowAt := newTat.Add(-lim.Per); allowAt.After(now) {
		return decide(false, allowAt.Sub(now), 0, interval, lim)
	}
	m.tat[key] = newTat
	return decide(true, 0, newTat.Sub(now), interval, lim)
}
