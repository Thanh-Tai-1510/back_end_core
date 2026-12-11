// Package sse is the only way an operation streams Server-Sent Events (rule GO8).
//
// A stream outlives the server's WriteTimeout: before every write the helper pushes the
// connection's write deadline forward, and a heartbeat comment every HeartbeatInterval
// keeps idle streams (an LLM thinking) alive through proxies. Streams end when the
// client disconnects, when the handler returns, or when the server shuts down.
//
//	sse.Register(api, huma.Operation{...}, map[string]any{"token": tokenEvent{}},
//		func(ctx context.Context, in *runInput) (sse.StreamFunc, error) {
//			run, err := svc.start(ctx, in)          // errors here are normal JSON errors
//			if err != nil {
//				return nil, err
//			}
//			return func(ctx context.Context, s *sse.Stream) {
//				for tok := range run.Tokens(ctx) {
//					if s.Send("token", tok) != nil { // client gone
//						return
//					}
//				}
//			}, nil
//		})
package sse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// HeartbeatInterval is how often an idle stream sends a comment line. Most proxies
// drop a silent connection after 60s; 15s leaves plenty of margin.
var HeartbeatInterval = 15 * time.Second

// WriteTimeout bounds one write. A client that stops reading for longer is dropped,
// so a stuck client cannot pin a goroutine forever.
var WriteTimeout = 10 * time.Second

// ErrClosed is returned by Send after the stream has ended.
var ErrClosed = errors.New("sse: stream closed")

// StreamFunc produces the events of one stream. It runs after the 200 status and
// headers have been sent, so it reports failures as events, not as HTTP errors.
// ctx is cancelled when the client leaves or the server shuts down.
type StreamFunc func(ctx context.Context, s *Stream)

// Register adds an SSE operation. events maps each event name to the Go type of its data,
// for the OpenAPI document. open runs first and may still fail with a normal JSON error
// (validation, 404, 403...); the stream starts only when it returns a StreamFunc.
func Register[I any](api huma.API, op huma.Operation, events map[string]any, open func(ctx context.Context, in *I) (StreamFunc, error)) {
	document(api, &op, events)
	huma.Register(api, op, func(ctx context.Context, in *I) (*huma.StreamResponse, error) {
		run, err := open(ctx, in)
		if err != nil {
			return nil, err
		}
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			serve(hctx, events, run)
		}}, nil
	})
}

// Stream writes events to one client. Send and Comment are safe for concurrent use.
type Stream struct {
	mu     sync.Mutex
	w      io.Writer
	rc     *http.ResponseController
	events map[string]any
	seq    int64
	closed bool
}

// Send writes one event. Its id is a sequence number starting at 1, so a client can
// tell whether it missed events. It returns an error once the client is gone: the
// StreamFunc should then return.
func (s *Stream) Send(event string, data any) error {
	if _, ok := s.events[event]; !ok {
		// Programming error: the event is missing from the OpenAPI document.
		return fmt.Errorf("sse: event %q not declared in Register", event)
	}
	b, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("sse: encode %s: %w", event, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	s.seq++
	var buf strings.Builder
	buf.WriteString("id: ")
	buf.WriteString(strconv.FormatInt(s.seq, 10))
	buf.WriteString("\nevent: ")
	buf.WriteString(event)
	buf.WriteString("\ndata: ")
	buf.Write(b) // json.Marshal never emits raw newlines, so one data line is enough
	buf.WriteString("\n\n")
	return s.write(buf.String())
}

// Comment writes a comment line, which clients ignore. Used for heartbeats.
func (s *Stream) Comment(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	// A line break would end the comment and let text inject a field.
	text = strings.NewReplacer("\r", " ", "\n", " ").Replace(text)
	return s.write(": " + text + "\n\n")
}

// write must be called with s.mu held.
func (s *Stream) write(chunk string) error {
	// Moving the deadline forward is what lets a stream outlive server.WriteTimeout.
	_ = s.rc.SetWriteDeadline(time.Now().Add(WriteTimeout))
	if _, err := io.WriteString(s.w, chunk); err != nil {
		s.closed = true
		return err
	}
	if err := s.rc.Flush(); err != nil {
		s.closed = true
		return err
	}
	return nil
}

func (s *Stream) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}

// serve runs one stream to completion.
func serve(hctx huma.Context, events map[string]any, run StreamFunc) {
	hctx.SetHeader("Content-Type", "text/event-stream")
	hctx.SetHeader("Cache-Control", "no-store")
	// nginx buffers responses by default, which would hold every event back.
	hctx.SetHeader("X-Accel-Buffering", "no")
	hctx.SetStatus(http.StatusOK)

	w := hctx.BodyWriter()
	s := &Stream{w: w, rc: http.NewResponseController(unwrapWriter(w)), events: events}

	ctx, cancel := context.WithCancel(hctx.Context())
	defer cancel()
	stopOnShutdown(ctx, cancel)

	// Send headers now, so the client's EventSource fires onopen before the first event.
	if err := s.Comment("open"); err != nil {
		return
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		t := time.NewTicker(HeartbeatInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if s.Comment("ping") != nil {
					cancel() // client gone: stop the producer too
					return
				}
			}
		}
	})

	run(ctx, s)
	cancel()
	wg.Wait()
	s.close()
}

// unwrapWriter returns the writer itself; http.ResponseController follows Unwrap
// chains (Gin's writer has one), so nothing else is needed. It exists to document that.
func unwrapWriter(w io.Writer) http.ResponseWriter {
	if rw, ok := w.(http.ResponseWriter); ok {
		return rw
	}
	return discardResponseWriter{w}
}

// discardResponseWriter adapts a plain writer (only in tests with exotic adapters).
type discardResponseWriter struct{ io.Writer }

func (discardResponseWriter) Header() http.Header { return http.Header{} }
func (discardResponseWriter) WriteHeader(int)     {}

// document adds the text/event-stream response to the operation's OpenAPI entry.
func document(api huma.API, op *huma.Operation, events map[string]any) {
	if op.Responses == nil {
		op.Responses = map[string]*huma.Response{}
	}
	names := make([]string, 0, len(events))
	for name := range events {
		names = append(names, name)
	}
	sort.Strings(names)

	variants := make([]*huma.Schema, 0, len(names))
	for _, name := range names {
		variants = append(variants, &huma.Schema{
			Title: "Event " + name,
			Type:  huma.TypeObject,
			Properties: map[string]*huma.Schema{
				"id":    {Type: huma.TypeInteger, Description: "Sequence number, starting at 1."},
				"event": {Type: huma.TypeString, Enum: []any{name}},
				"data":  api.OpenAPI().Components.Schemas.Schema(deref(events[name]), true, name),
			},
			Required: []string{"id", "event", "data"},
		})
	}
	op.Responses["200"] = &huma.Response{
		Description: "Server-Sent Events stream. Comment lines (': ping') are heartbeats.",
		Content: map[string]*huma.MediaType{
			"text/event-stream": {Schema: &huma.Schema{
				Type:  huma.TypeArray,
				Items: &huma.Schema{OneOf: variants},
			}},
		},
	}
}
