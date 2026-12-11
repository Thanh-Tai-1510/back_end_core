package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server/servertest"
)

// fakePinger stands in for the database: this is why health depends on an
// interface instead of *pgxpool.Pool.
type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func get(t *testing.T, db pinger, path string) *httptest.ResponseRecorder {
	api := servertest.New(t, auth.Config{}, New(db))
	return servertest.Do(api.Server.Handler, http.MethodGet, path, "", false)
}

func TestCheckIgnoresDatabase(t *testing.T) {
	// Liveness stays green even when the DB is down: restarting would not fix the DB.
	w := get(t, fakePinger{err: errors.New("down")}, "/api/v1/health")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestReady(t *testing.T) {
	t.Run("database up", func(t *testing.T) {
		w := get(t, fakePinger{}, "/api/v1/health/ready")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ready"`) {
			t.Errorf("got %d %s, want 200 ready", w.Code, w.Body.String())
		}
	})

	t.Run("database down", func(t *testing.T) {
		w := get(t, fakePinger{err: errors.New("dial tcp 10.0.0.1:5432: refused")}, "/api/v1/health/ready")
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
