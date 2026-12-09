package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// fakePinger stands in for the database: this is why health depends on an
// interface instead of *pgxpool.Pool.
type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func get(db pinger, path string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	New(db).RegisterRoutes(r.Group(""))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestCheckIgnoresDatabase(t *testing.T) {
	// Liveness stays green even when the DB is down: restarting would not fix the DB.
	w := get(fakePinger{err: errors.New("down")}, "/health")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestReady(t *testing.T) {
	t.Run("database up", func(t *testing.T) {
		w := get(fakePinger{}, "/health/ready")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ready"`) {
			t.Errorf("got %d %s, want 200 ready", w.Code, w.Body.String())
		}
	})

	t.Run("database down", func(t *testing.T) {
		w := get(fakePinger{err: errors.New("dial tcp 10.0.0.1:5432: refused")}, "/health/ready")
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want 503", w.Code)
		}
		if !strings.Contains(w.Body.String(), "SERVICE_UNAVAILABLE") {
			t.Errorf("body %s, want code SERVICE_UNAVAILABLE", w.Body.String())
		}
		if strings.Contains(w.Body.String(), "10.0.0.1") {
			t.Error("internal ping error leaked to the client")
		}
	})
}
