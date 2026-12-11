package cache

import (
	"context"
	"sync"
)

// subscriberBuffer is how many messages a slow subscriber may lag before new ones
// are dropped for it. Messages are hints ("run 42 changed"): a subscriber that may
// have missed some re-reads the state from Postgres.
const subscriberBuffer = 64

// Bus publishes small messages to every subscriber of a channel, across processes
// through Redis (api ↔ worker), or within the process when Redis is unavailable.
type Bus struct {
	c     *Conn
	local *localBus
}

// NewBus returns a bus on c.
func NewBus(c *Conn) *Bus {
	return &Bus{c: c, local: &localBus{subs: map[string]map[chan []byte]struct{}{}}}
}

// Publish sends payload to channel. When Redis fails the message is delivered to this
// process's subscribers only, and the Redis error is returned so the caller can log it.
func (b *Bus) Publish(ctx context.Context, channel string, payload []byte) error {
	if b.c.usable() {
		err := b.c.rdb.Publish(ctx, b.c.key("ps", channel), payload).Err()
		if err == nil {
			return nil
		}
		b.c.failed(err)
		b.local.publish(channel, payload)
		return err
	}
	b.local.publish(channel, payload)
	if b.c.rdb != nil {
		return errNoRedis
	}
	return nil
}

// Subscribe returns a channel of messages published to channel. It is closed when
// ctx ends. Redis reconnects on its own; messages sent while it is down are lost.
func (b *Bus) Subscribe(ctx context.Context, channel string) <-chan []byte {
	out := make(chan []byte, subscriberBuffer)
	local := b.local.subscribe(channel)

	var redisMsgs <-chan *redisMessage
	if b.c.rdb != nil {
		redisMsgs = b.redisSubscribe(ctx, channel)
	}

	go func() {
		defer close(out)
		defer b.local.unsubscribe(channel, local)
		for {
			var msg []byte
			select {
			case <-ctx.Done():
				return
			case msg = <-local:
			case m, ok := <-redisMsgs:
				if !ok {
					redisMsgs = nil // Redis subscription ended; keep local delivery
					continue
				}
				msg = m.payload
			}
			select {
			case out <- msg:
			default: // subscriber too slow: drop
			}
		}
	}()
	return out
}

type redisMessage struct{ payload []byte }

func (b *Bus) redisSubscribe(ctx context.Context, channel string) <-chan *redisMessage {
	ps := b.c.rdb.Subscribe(ctx, b.c.key("ps", channel))
	out := make(chan *redisMessage, subscriberBuffer)
	go func() {
		defer close(out)
		defer func() { _ = ps.Close() }()
		ch := ps.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case m, ok := <-ch:
				if !ok {
					return
				}
				select {
				case out <- &redisMessage{payload: []byte(m.Payload)}:
				default:
				}
			}
		}
	}()
	return out
}

// localBus delivers within the process.
type localBus struct {
	mu   sync.Mutex
	subs map[string]map[chan []byte]struct{}
}

func (l *localBus) subscribe(channel string) chan []byte {
	ch := make(chan []byte, subscriberBuffer)
	l.mu.Lock()
	if l.subs[channel] == nil {
		l.subs[channel] = map[chan []byte]struct{}{}
	}
	l.subs[channel][ch] = struct{}{}
	l.mu.Unlock()
	return ch
}

func (l *localBus) unsubscribe(channel string, ch chan []byte) {
	l.mu.Lock()
	delete(l.subs[channel], ch)
	if len(l.subs[channel]) == 0 {
		delete(l.subs, channel)
	}
	l.mu.Unlock()
}

func (l *localBus) publish(channel string, payload []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ch := range l.subs[channel] {
		select {
		case ch <- payload:
		default:
		}
	}
}
