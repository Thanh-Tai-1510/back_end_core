package sse

import (
	"context"
	"reflect"
)

// http.Server.Shutdown waits for active requests but never cancels their context, so
// an open stream would hold shutdown until its timeout. The server closes a channel
// when shutdown starts (RegisterOnShutdown) and hands it to every request through
// WithShutdown; streams watch it and end cleanly.

type shutdownKey struct{}

// WithShutdown returns ctx carrying done, a channel closed when the server starts
// shutting down. The server's middleware calls it for every request.
func WithShutdown(ctx context.Context, done <-chan struct{}) context.Context {
	return context.WithValue(ctx, shutdownKey{}, done)
}

// stopOnShutdown cancels a stream's context when the server starts shutting down.
// The goroutine ends with ctx, so it never outlives the stream.
func stopOnShutdown(ctx context.Context, cancel context.CancelFunc) {
	done, _ := ctx.Value(shutdownKey{}).(<-chan struct{})
	if done == nil {
		return
	}
	go func() {
		select {
		case <-done:
			cancel()
		case <-ctx.Done():
		}
	}()
}

// deref returns the non-pointer type of v, for schema generation.
func deref(v any) reflect.Type {
	t := reflect.TypeOf(v)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}
