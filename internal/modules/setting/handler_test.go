package setting

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server/servertest"
)

// These tests cover access control and input validation: every case is rejected
// before the handler reaches the service, so no database is needed (svc stays nil).
// Repository behaviour runs against a real PostgreSQL in the integration tests.
func newTestModule() *Module { return &Module{h: &handler{svc: nil}} }

func TestHandlerRejectsBadInput(t *testing.T) {
	api := servertest.New(t, auth.Config{Users: servertest.User(PermRead, PermWrite)}, newTestModule())

	tests := []struct {
		name    string
		method  string
		path    string
		body    string
		wantMsg string
	}{
		{"missing key", http.MethodPost, "/api/v1/settings", `{"value":"x"}`, "key"},
		{"empty value", http.MethodPost, "/api/v1/settings", `{"key":"k","value":""}`, "body.value"},
		{"not JSON", http.MethodPost, "/api/v1/settings", `{"key":`, "JSON"},
		{"unknown field", http.MethodPost, "/api/v1/settings", `{"key":"k","value":"v","x":1}`, "x"},
		{"update without value", http.MethodPut, "/api/v1/settings/k", `{"description":"d"}`, "value"},
		{"page is not a number", http.MethodGet, "/api/v1/settings?page=abc", "", "query.page"},
		{"page_size too big", http.MethodGet, "/api/v1/settings?page_size=500", "", "query.page_size"},
		{"slash in key", http.MethodPost, "/api/v1/settings", `{"key":"a/b","value":"x"}`, "body.key"},
		{"space in key", http.MethodPost, "/api/v1/settings", `{"key":"a b","value":"x"}`, "body.key"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := servertest.Do(api.Server.Handler, tt.method, tt.path, tt.body, true)
			if w.Code != http.StatusUnprocessableEntity && w.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400/422 (%s)", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), tt.wantMsg) {
				t.Errorf("body %s, want it to contain %q", w.Body.String(), tt.wantMsg)
			}
			if !strings.Contains(w.Body.String(), `"error":{"code":`) {
				t.Errorf("body %s is not the standard error shape", w.Body.String())
			}
		})
	}
}

// TestAccessMatrix: each permission set × each operation (rule GO20).
func TestAccessMatrix(t *testing.T) {
	ops := []struct {
		method, path, body string
		need               string
	}{
		{http.MethodGet, "/api/v1/settings", "", PermRead},
		{http.MethodGet, "/api/v1/settings/k", "", PermRead},
		{http.MethodPost, "/api/v1/settings", `{"key":"k","value":"v"}`, PermWrite},
		{http.MethodPut, "/api/v1/settings/k", `{"value":"v"}`, PermWrite},
		{http.MethodDelete, "/api/v1/settings/k", "", PermWrite},
	}
	roles := map[string][]string{"none": nil, "reader": {PermRead}, "writer": {PermWrite}}

	for role, perms := range roles {
		api := servertest.New(t, auth.Config{Users: servertest.User(perms...)}, newTestModule())
		for _, op := range ops {
			w := servertest.Do(api.Server.Handler, op.method, op.path, op.body, true)
			allowed := false
			for _, p := range perms {
				allowed = allowed || p == op.need
			}
			if allowed && w.Code == http.StatusForbidden || !allowed && w.Code != http.StatusForbidden {
				t.Errorf("%s %s as %s: status %d, allowed=%v", op.method, op.path, role, w.Code, allowed)
			}
		}
	}

	t.Run("anonymous gets 401", func(t *testing.T) {
		api := servertest.New(t, auth.Config{Users: servertest.User(PermRead)}, newTestModule())
		w := servertest.Do(api.Server.Handler, http.MethodGet, "/api/v1/settings", "", false)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", w.Code)
		}
	})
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
		var ae *apperror.AppError
		if !errors.As(mapErr(tt.in), &ae) || ae.Status != tt.wantCode {
			t.Errorf("mapErr(%v) = %v, want status %d", tt.in, mapErr(tt.in), tt.wantCode)
		}
	}
	if mapErr(nil) != nil {
		t.Error("mapErr(nil) must stay nil")
	}
}
