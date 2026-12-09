package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/gin-gonic/gin"
)

const genericMsg = "internal server error, please try again later"

type errorJSON struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func TestError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantMsg    string
	}{
		{"app error passes through", apperror.NotFound("setting not found"), http.StatusNotFound, "NOT_FOUND", "setting not found"},
		{"wrapped app error is found", fmt.Errorf("service: %w", apperror.Conflict("duplicate")), http.StatusConflict, "CONFLICT", "duplicate"},
		{"plain error is hidden", errors.New("password authentication failed for user n8n"), http.StatusInternalServerError, "INTERNAL", genericMsg},
		{"internal app error is hidden", apperror.Internal("db at 10.0.0.1 is down"), http.StatusInternalServerError, "INTERNAL", genericMsg},
		{"503 passes through", apperror.ServiceUnavailable("database is not reachable"), http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "database is not reachable"},
		{"nil error becomes 500", nil, http.StatusInternalServerError, "INTERNAL", genericMsg},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)

			Error(c, tt.err)

			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tt.wantStatus)
			}
			var body errorJSON
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("response is not JSON: %v (%s)", err, w.Body.String())
			}
			if body.Error.Code != tt.wantCode || body.Error.Message != tt.wantMsg {
				t.Errorf("error = %+v, want code %q message %q", body.Error, tt.wantCode, tt.wantMsg)
			}
			// The real error must be recorded for the Logger middleware.
			if len(c.Errors) != 1 {
				t.Errorf("c.Errors has %d entries, want 1", len(c.Errors))
			}
			if !c.IsAborted() {
				t.Error("context should be aborted")
			}
		})
	}
}

func TestOKAndCreated(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	OK(c, map[string]int{"a": 1})
	if w.Code != http.StatusOK || w.Body.String() != `{"data":{"a":1}}` {
		t.Errorf("OK wrote %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	Created(c, map[string]int{"a": 1})
	if w.Code != http.StatusCreated {
		t.Errorf("Created wrote status %d", w.Code)
	}
}

func TestNewPageResultNeverNull(t *testing.T) {
	var none []string // nil slice, as a repository returns for zero rows
	b, err := json.Marshal(NewPageResult(none, PageQuery{Page: 1, PageSize: 20}, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"items":[]`) {
		t.Errorf("got %s, want items to be []", b)
	}
}

func TestBindPage(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		query      string
		wantErr    bool
		wantPage   int
		wantSize   int
		wantOffset int
	}{
		{"", false, 1, 20, 0},
		{"?page=3&page_size=10", false, 3, 10, 20},
		{"?page_size=100", false, 1, 100, 0},
		{"?page_size=101", true, 0, 0, 0},
		{"?page=0", false, 1, 20, 0}, // 0 means "not set" → default
		{"?page=-1", true, 0, 0, 0},
		{"?page=abc", true, 0, 0, 0},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, "/"+tt.query, nil)

			q, err := BindPage(c)

			if tt.wantErr {
				var appErr *apperror.AppError
				if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
					t.Fatalf("want 400 AppError, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if q.Page != tt.wantPage || q.PageSize != tt.wantSize || q.Offset() != tt.wantOffset {
				t.Errorf("got page=%d size=%d offset=%d, want %d %d %d",
					q.Page, q.PageSize, q.Offset(), tt.wantPage, tt.wantSize, tt.wantOffset)
			}
		})
	}
}
