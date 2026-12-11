package cache

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

var discard = slog.New(slog.DiscardHandler)

// setup returns a Conn on a fresh in-process Redis, and that Redis.
func setup(t *testing.T) (*Conn, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	c, err := Open(context.Background(), "redis://"+mr.Addr()+"/0", "t:", discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, mr
}

// modes runs f once with Redis and once without (REDIS_URL empty).
func modes(t *testing.T, f func(t *testing.T, c *Conn)) {
	t.Run("redis", func(t *testing.T) { c, _ := setup(t); f(t, c) })
	t.Run("memory", func(t *testing.T) {
		c, err := Open(context.Background(), "", "t:", discard)
		if err != nil {
			t.Fatal(err)
		}
		f(t, c)
	})
}

func TestCacheRoundTrip(t *testing.T) {
	modes(t, func(t *testing.T, c *Conn) {
		ctx := context.Background()
		ca := NewCache(c)
		ca.Set(ctx, "k", []byte("v"), time.Minute)
		if b, ok := ca.Get(ctx, "k"); !ok || string(b) != "v" {
			t.Fatalf("Get = %q %v", b, ok)
		}
		if err := ca.Delete(ctx, "k"); err != nil {
			t.Fatal(err)
		}
		if _, ok := ca.Get(ctx, "k"); ok {
			t.Error("hit after Delete")
		}
	})
}

func TestTTLIsAlwaysBounded(t *testing.T) {
	c, mr := setup(t)
	NewCache(c).Set(context.Background(), "k", []byte("v"), 0)
	if ttl := mr.TTL("t:c:k"); ttl <= 0 || ttl > MaxTTL {
		t.Errorf("TTL = %v, want (0, %v]", ttl, MaxTTL)
	}
}

func TestRememberSharesOneLoad(t *testing.T) {
	modes(t, func(t *testing.T, c *Conn) {
		ca := NewCache(c)
		var loads atomic.Int32
		release := make(chan struct{})
		load := func(context.Context) (int, error) {
			loads.Add(1)
			<-release
			return 42, nil
		}
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				if v, err := Remember(context.Background(), ca, "answer", time.Minute, load); err != nil || v != 42 {
					t.Errorf("Remember = %d, %v", v, err)
				}
			})
		}
		time.Sleep(50 * time.Millisecond)
		close(release)
		wg.Wait()
		if n := loads.Load(); n != 1 {
			t.Errorf("load ran %d times, want 1", n)
		}
		// Now cached: no further load.
		if _, err := Remember(context.Background(), ca, "answer", time.Minute, load); err != nil || loads.Load() != 1 {
			t.Errorf("second Remember loaded again (%d) or failed: %v", loads.Load(), err)
		}
	})
}

func TestRememberDoesNotCacheErrors(t *testing.T) {
	ca := NewCache(mustMem(t))
	boom := errors.New("db down")
	if _, err := Remember(context.Background(), ca, "k", time.Minute, func(context.Context) (int, error) { return 0, boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if _, ok := ca.Get(context.Background(), "k"); ok {
		t.Error("an error result was cached")
	}
}

// TestRedisDown is rule GO25: with Redis gone, reads fall through to the loader,
// rate limiting keeps working in memory, and the bus still delivers in process.
func TestRedisDown(t *testing.T) {
	c, mr := setup(t)
	mr.Close()
	ctx := context.Background()

	start := time.Now()
	v, err := Remember(ctx, NewCache(c), "k", time.Minute, func(context.Context) (string, error) { return "from-db", nil })
	if err != nil || v != "from-db" {
		t.Fatalf("Remember = %q, %v", v, err)
	}

	lim := NewLimiter(c)
	allowed := 0
	for range 5 {
		if lim.Allow(ctx, "ip:1", Limit{Rate: 3, Per: time.Minute}).Allowed {
			allowed++
		}
	}
	if allowed != 3 {
		t.Errorf("fallback limiter allowed %d of 5, want 3", allowed)
	}

	bus := NewBus(c)
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sub := bus.Subscribe(sctx, "runs")
	if err := bus.Publish(ctx, "runs", []byte("changed")); err == nil {
		t.Error("Publish hid the Redis failure")
	}
	select {
	case m := <-sub:
		if string(m) != "changed" {
			t.Errorf("got %q", m)
		}
	case <-time.After(time.Second):
		t.Error("message not delivered in process while Redis is down")
	}

	// The circuit is open: all of the above must not have waited on Redis timeouts.
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("fallbacks took %v: requests are waiting on a dead Redis", d)
	}
}

func TestLimiter(t *testing.T) {
	modes(t, func(t *testing.T, c *Conn) {
		ctx := context.Background()
		lim := NewLimiter(c)
		now := time.Unix(1_800_000_000, 0)
		lim.now = func() time.Time { return now }
		l := Limit{Rate: 5, Per: 10 * time.Second} // one every 2s, burst 5

		for i := range 5 {
			d := lim.Allow(ctx, "u1", l)
			if !d.Allowed || d.Remaining != 4-i {
				t.Fatalf("call %d: %+v, want allowed with %d remaining", i, d, 4-i)
			}
		}
		d := lim.Allow(ctx, "u1", l)
		if d.Allowed || d.RetryAfter != 2*time.Second {
			t.Fatalf("6th call: %+v, want denied, retry after 2s", d)
		}
		if !lim.Allow(ctx, "u2", l).Allowed {
			t.Error("keys are not independent")
		}
		now = now.Add(2 * time.Second)
		if !lim.Allow(ctx, "u1", l).Allowed {
			t.Error("not allowed again after one interval")
		}
	})
}

func TestBusAcrossProcesses(t *testing.T) {
	mr := miniredis.RunT(t)
	open := func() *Conn {
		c, err := Open(context.Background(), "redis://"+mr.Addr(), "t:", discard)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	api, worker := NewBus(open()), NewBus(open())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub := api.Subscribe(ctx, "runs")
	time.Sleep(100 * time.Millisecond) // let SUBSCRIBE reach Redis

	if err := worker.Publish(ctx, "runs", []byte("run-1")); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-sub:
		if string(m) != "run-1" {
			t.Errorf("got %q", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("message from the other process not received")
	}

	cancel()
	select {
	case _, ok := <-sub:
		if ok {
			t.Error("unexpected message after cancel")
		}
	case <-time.After(time.Second):
		t.Error("subscription not closed after ctx ended")
	}
}

func mustMem(t *testing.T) *Conn {
	c, err := Open(context.Background(), "", "t:", discard)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
