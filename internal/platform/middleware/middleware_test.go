package middleware

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/gin-gonic/gin"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func newEngine(mw ...gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(mw...)
	return r
}

func serve(r http.Handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRequestID(t *testing.T) {
	r := newEngine(RequestID())
	// The handler echoes the ID it sees in the request context.
	r.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, RequestIDFromContext(c.Request.Context()))
	})

	t.Run("generated when missing", func(t *testing.T) {
		w := serve(r, httptest.NewRequest(http.MethodGet, "/", nil))
		id := w.Header().Get(HeaderRequestID)
		if id == "" || id != w.Body.String() {
			t.Errorf("header %q, context %q: want the same non-empty ID", id, w.Body.String())
		}
	})

	t.Run("caller's valid ID is reused", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(HeaderRequestID, "n8n-test-123")
		w := serve(r, req)
		if got := w.Header().Get(HeaderRequestID); got != "n8n-test-123" {
			t.Errorf("got %q, want n8n-test-123", got)
		}
	})

	t.Run("unsafe ID is replaced", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(HeaderRequestID, "bad id!\nfake log line")
		w := serve(r, req)
		if got := w.Header().Get(HeaderRequestID); got == "" || strings.ContainsAny(got, " !\n") {
			t.Errorf("unsafe ID was kept: %q", got)
		}
	})
}

func TestLoggerRecordsRealError(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, nil))

	r := newEngine(RequestID(), Logger(l))
	r.GET("/fail", func(c *gin.Context) {
		httpx.Error(c, errors.New("connection refused to 10.0.0.1"))
	})

	w := serve(r, httptest.NewRequest(http.MethodGet, "/fail", nil))

	if strings.Contains(w.Body.String(), "10.0.0.1") {
		t.Error("internal error leaked to the client")
	}
	log := buf.String()
	for _, want := range []string{"request failed", "status=500", "connection refused to 10.0.0.1", "request_id="} {
		if !strings.Contains(log, want) {
			t.Errorf("log %q does not contain %q", log, want)
		}
	}
}

func TestRecover(t *testing.T) {
	r := newEngine(Recover(discard))
	r.GET("/panic", func(c *gin.Context) { panic("boom") })

	w := serve(r, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"code":"INTERNAL"`) {
		t.Errorf("body %s is not the standard error JSON", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "boom") {
		t.Error("panic value leaked to the client")
	}
}

func TestBodyLimit(t *testing.T) {
	const limit = 32

	r := newEngine(BodyLimit(limit))
	r.POST("/", func(c *gin.Context) {
		var dst map[string]any
		if err := httpx.BindJSON(c, &dst); err != nil {
			httpx.Error(c, err)
			return
		}
		httpx.OK(c, dst)
	})

	big := `{"name":"` + strings.Repeat("a", 100) + `"}`

	t.Run("declared too large", func(t *testing.T) {
		w := serve(r, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(big)))
		if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "PAYLOAD_TOO_LARGE") {
			t.Errorf("got %d %s, want 413 PAYLOAD_TOO_LARGE", w.Code, w.Body.String())
		}
	})

	t.Run("unknown length, too large while streaming", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(big))
		req.ContentLength = -1 // like a chunked upload: only MaxBytesReader can catch it
		w := serve(r, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("got %d %s, want 413", w.Code, w.Body.String())
		}
	})

	t.Run("small body passes", func(t *testing.T) {
		w := serve(r, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"tai"}`)))
		if w.Code != http.StatusOK {
			t.Errorf("got %d %s, want 200", w.Code, w.Body.String())
		}
	})
}

func TestCORS(t *testing.T) {
	const allowed = "http://app.test"

	r := newEngine(CORS([]string{allowed}))
	r.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })

	request := func(method, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if method == http.MethodOptions {
			req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		}
		return serve(r, req)
	}

	t.Run("no origin, no CORS headers", func(t *testing.T) {
		if got := request(http.MethodGet, "").Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("got %q, want none", got)
		}
	})

	t.Run("allowed origin", func(t *testing.T) {
		w := request(http.MethodGet, allowed)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != allowed {
			t.Errorf("Allow-Origin = %q, want %q", got, allowed)
		}
		if got := w.Header().Get("Access-Control-Expose-Headers"); got != HeaderRequestID {
			t.Errorf("Expose-Headers = %q, want %q", got, HeaderRequestID)
		}
	})

	t.Run("other origin is not allowed", func(t *testing.T) {
		if got := request(http.MethodGet, "http://evil.test").Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("got %q, want none", got)
		}
	})

	t.Run("preflight is answered with 204", func(t *testing.T) {
		w := request(http.MethodOptions, allowed)
		if w.Code != http.StatusNoContent {
			t.Errorf("status = %d, want 204", w.Code)
		}
		if !strings.Contains(w.Header().Get("Access-Control-Allow-Methods"), http.MethodPost) {
			t.Errorf("Allow-Methods = %q, want it to include POST", w.Header().Get("Access-Control-Allow-Methods"))
		}
	})

	t.Run("wildcard allows any origin", func(t *testing.T) {
		rAll := newEngine(CORS([]string{"*"}))
		rAll.GET("/", func(c *gin.Context) { c.Status(http.StatusOK) })
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Origin", "http://anything.test")
		if got := serve(rAll, req).Header().Get("Access-Control-Allow-Origin"); got != "http://anything.test" {
			t.Errorf("got %q", got)
		}
	})
}

func TestSecurityHeaders(t *testing.T) {
	ok := func(c *gin.Context) { c.Status(http.StatusOK) }

	dev := newEngine(SecurityHeaders(false))
	dev.GET("/api", ok)
	dev.GET("/swagger/index.html", ok)

	w := serve(dev, httptest.NewRequest(http.MethodGet, "/api", nil))
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff")
	}
	if w.Header().Get("Content-Security-Policy") == "" {
		t.Error("missing CSP on API route")
	}
	if w.Header().Get("Strict-Transport-Security") != "" {
		t.Error("HSTS must not be sent in dev")
	}

	w = serve(dev, httptest.NewRequest(http.MethodGet, "/swagger/index.html", nil))
	if w.Header().Get("Content-Security-Policy") != "" {
		t.Error("CSP would break Swagger UI")
	}

	prod := newEngine(SecurityHeaders(true))
	prod.GET("/api", ok)
	if serve(prod, httptest.NewRequest(http.MethodGet, "/api", nil)).Header().Get("Strict-Transport-Security") == "" {
		t.Error("missing HSTS in prod")
	}
}

func TestSecurityHeadersNoStore(t *testing.T) {
	r := newEngine(SecurityHeaders(false))
	r.GET("/api/v1/x", func(c *gin.Context) { c.Status(http.StatusOK) })

	w := serve(r, httptest.NewRequest(http.MethodGet, "/api/v1/x", nil))
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}
