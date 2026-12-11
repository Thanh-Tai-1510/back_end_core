package httpclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/middleware"
	"github.com/gin-gonic/gin"
)

// requestIDContext returns a context holding id the same way the RequestID middleware does.
func requestIDContext(t *testing.T, id string) context.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var ctx context.Context
	r := gin.New()
	r.Use(middleware.RequestID())
	r.GET("/", func(c *gin.Context) { ctx = c.Request.Context() })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(middleware.HeaderRequestID, id)
	r.ServeHTTP(httptest.NewRecorder(), req)
	return ctx
}

func TestJSONRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/runs" || r.Header.Get(middleware.HeaderRequestID) != "req-123" || r.Header.Get("X-Key") != "k" {
			http.Error(w, "bad request: "+r.URL.Path, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"r1"}`))
	}))
	defer srv.Close()

	c := New(Options{Name: "agent", BaseURL: srv.URL + "/api", Header: http.Header{"X-Key": {"k"}}})
	var out struct{ ID string }
	if err := c.JSON(requestIDContext(t, "req-123"), http.MethodPost, "/runs", map[string]int{"a": 1}, &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != "r1" {
		t.Errorf("out = %+v", out)
	}
}

func TestErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fail":
			http.Error(w, "boom", http.StatusBadGateway)
		case "/big":
			_, _ = w.Write([]byte(`"` + strings.Repeat("a", 200) + `"`))
		case "/slow":
			time.Sleep(300 * time.Millisecond)
		case "/redirect":
			http.Redirect(w, r, "http://example.invalid/steal", http.StatusFound)
		}
	}))
	defer srv.Close()
	c := New(Options{Name: "svc", BaseURL: srv.URL, Timeout: 100 * time.Millisecond, MaxResponseBytes: 100})
	ctx := context.Background()

	var se *StatusError
	if err := c.JSON(ctx, http.MethodGet, "/fail", nil, nil); !errors.As(err, &se) || se.Status != 502 || se.Body != "boom" {
		t.Errorf("fail: %v", err)
	}
	if err := c.JSON(ctx, http.MethodGet, "/big", nil, nil); !errors.Is(err, ErrTooLarge) {
		t.Errorf("big: %v, want ErrTooLarge", err)
	}
	if err := c.JSON(ctx, http.MethodGet, "/slow", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("slow: %v, want deadline exceeded", err)
	}
	if err := c.JSON(ctx, http.MethodGet, "/redirect", nil, nil); !errors.As(err, &se) || se.Status != http.StatusFound {
		t.Errorf("cross-host redirect was followed: %v", err)
	}
}

func TestInvalidBaseURLPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic for a file:// base URL")
		}
	}()
	New(Options{BaseURL: "file:///etc"})
}
