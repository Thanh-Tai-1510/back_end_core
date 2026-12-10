package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/gin-gonic/gin"
)

type sampleRequest struct {
	Name  string `json:"name" binding:"required,max=10"`
	Email string `json:"email" binding:"required,email"`
}

func TestBindJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	SetupValidator() // use JSON field names in validation messages, same as server.New

	tests := []struct {
		name    string
		body    string
		wantMsg string // empty means no error expected
	}{
		{"valid", `{"name":"tai","email":"tai@example.com"}`, ""},
		{"empty body", ``, "request body is empty"},
		{"bad syntax", `{"name": tai}`, "not valid JSON"},
		{"wrong type", `{"name":123,"email":"tai@example.com"}`, "name has wrong type"},
		{"missing name", `{"email":"tai@example.com"}`, "name is required"},
		{"name too long", `{"name":"abcdefghijk","email":"tai@example.com"}`, "name must be at most 10 characters"},
		{"bad email", `{"name":"tai","email":"x"}`, "email must be a valid email address"},
		{"truncated", `{"name":"tai"`, "not valid JSON"},
		{"array body", `[]`, "request body has wrong type, expected object"},
		{"unknown field", `{"name":"tai","email":"tai@example.com","nmae":"x"}`, `unknown field "nmae"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))
			c.Request.Header.Set("Content-Type", "application/json")

			var req sampleRequest
			err := BindJSON(c, &req)

			if tt.wantMsg == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				return
			}

			var appErr *apperror.AppError
			if !errors.As(err, &appErr) || appErr.Code != "BAD_REQUEST" {
				t.Fatalf("expected BAD_REQUEST AppError, got %v", err)
			}
			if !strings.Contains(appErr.Message, tt.wantMsg) {
				t.Errorf("message = %q, want it to contain %q", appErr.Message, tt.wantMsg)
			}
		})
	}
}
