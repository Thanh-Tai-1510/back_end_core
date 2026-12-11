package sse_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server/servertest"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/sse"
	"github.com/danielgtaylor/huma/v2"
)

type tick struct {
	N int `json:"n"`
}

type streamInput struct {
	Count int           `query:"count" minimum:"0" maximum:"100"`
	Every time.Duration `query:"every_ms"`
}

// streamModule streams count ticks, one every `every` milliseconds; count=0 fails
// before the stream starts, and count=100 streams until the context ends.
type streamModule struct{}

func (streamModule) RegisterRoutes(api huma.API) {
	sse.Register(api, huma.Operation{OperationID: "ticks", Method: http.MethodGet, Path: "/ticks", Metadata: auth.Public()},
		map[string]any{"tick": tick{}},
		func(_ context.Context, in *streamInput) (sse.StreamFunc, error) {
			if in.Count == 0 {
				return nil, apperror.NotFound("nothing to stream")
			}
			return func(ctx context.Context, s *sse.Stream) {
				for i := 1; i <= in.Count; i++ {
					select {
					case <-ctx.Done():
						return
					case <-time.After(in.Every * time.Millisecond):
					}
					if s.Send("tick", tick{N: i}) != nil {
						return
					}
				}
			}, nil
		})
}

// newServer starts a real HTTP server: write deadlines only exist on real connections.
func newServer(t *testing.T, writeTimeout time.Duration) (*httptest.Server, *http.Server) {
	t.Helper()
	api := servertest.New(t, auth.Config{}, streamModule{})
	ts := httptest.NewUnstartedServer(api.Server.Handler)
	ts.Config = api.Server
	ts.Config.WriteTimeout = writeTimeout
	ts.Start()
	t.Cleanup(ts.Close)
	return ts, ts.Config
}

// TestStreamOutlivesWriteTimeout is the G1 criterion "an SSE stream longer than
// WriteTimeout does not drop", scaled down: WriteTimeout 300ms, stream ~1.5s.
func TestStreamOutlivesWriteTimeout(t *testing.T) {
	old := sse.HeartbeatInterval
	sse.HeartbeatInterval = 100 * time.Millisecond
	t.Cleanup(func() { sse.HeartbeatInterval = old })

	ts, _ := newServer(t, 300*time.Millisecond)
	resp, err := http.Get(ts.URL + "/api/v1/ticks?count=5&every_ms=300")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}

	var ids, pings int
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "id: "):
			ids++
		case line == ": ping":
			pings++
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("stream broke: %v", err)
	}
	if ids != 5 {
		t.Errorf("got %d events, want 5", ids)
	}
	if pings == 0 {
		t.Error("no heartbeat while idle")
	}
}

func TestErrorBeforeStreamIsJSON(t *testing.T) {
	ts, _ := newServer(t, time.Second)
	resp, err := http.Get(ts.URL + "/api/v1/ticks?count=0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Errorf("got %d %s, want a 404 JSON error", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func TestShutdownEndsStreams(t *testing.T) {
	ts, srv := newServer(t, time.Second)
	resp, err := http.Get(ts.URL + "/api/v1/ticks?count=100&every_ms=50")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		done <- srv.Shutdown(ctx)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("shutdown waited for the stream: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("shutdown hung on an open stream")
	}
}

func TestOpenAPIDocumentsEvents(t *testing.T) {
	api := servertest.New(t, auth.Config{}, streamModule{}).Huma
	resp := api.OpenAPI().Paths["/ticks"].Get.Responses["200"]
	if resp == nil || resp.Content["text/event-stream"] == nil {
		t.Fatal("text/event-stream response not documented")
	}
}
