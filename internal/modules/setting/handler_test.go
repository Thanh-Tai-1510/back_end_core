package setting

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/gin-gonic/gin"
)

// These tests cover input validation only: every case is rejected before the
// handler reaches the service, so no database is needed (svc stays nil).
// Repository behaviour needs a real PostgreSQL and belongs in integration tests.
func TestHandlerRejectsBadInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	httpx.SetupValidator()

	r := gin.New()
	m := &Module{h: &handler{svc: nil}}
	m.RegisterRoutes(r.Group(""))

	tests := []struct {
		name    string
		method  string
		path    string
		body    string
		wantMsg string
	}{
		{"missing key", http.MethodPost, "/settings", `{"value":"x"}`, "key is required"},
		{"empty value", http.MethodPost, "/settings", `{"key":"k","value":""}`, "value is required"},
		{"not JSON", http.MethodPost, "/settings", `{"key":`, "not valid JSON"},
		{"update without value", http.MethodPut, "/settings/k", `{"description":"d"}`, "value is required"},
		{"page is not a number", http.MethodGet, "/settings?page=abc", "", "must be a number"},
		{"page_size too big", http.MethodGet, "/settings?page_size=500", "", "page_size must be at most 100"},
		{"slash in key", http.MethodPost, "/settings", `{"key":"a/b","value":"x"}`, "key may contain only"},
		{"space in key", http.MethodPost, "/settings", `{"key":"a b","value":"x"}`, "key may contain only"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (%s)", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), tt.wantMsg) {
				t.Errorf("body %s, want it to contain %q", w.Body.String(), tt.wantMsg)
			}
		})
	}
}

func TestMapErr(t *testing.T) {
	tests := []struct {
		in       error
		wantCode int
	}{
		{errNotFound, http.StatusNotFound},
		{errDuplicate, http.StatusConflict},
	}
	for _, tt := range tests {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		httpx.Error(c, mapErr(tt.in))
		if w.Code != tt.wantCode {
			t.Errorf("mapErr(%v) → status %d, want %d", tt.in, w.Code, tt.wantCode)
		}
	}
	if mapErr(nil) != nil {
		t.Error("mapErr(nil) must stay nil")
	}
}
