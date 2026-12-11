// Package health serves liveness and readiness checks for load balancers,
// Docker and Kubernetes. It owns no DB table, so it only needs routes.go and dto.go.
package health

import (
	"context"
	"net/http"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/danielgtaylor/huma/v2"
)

// pinger is all health needs from a dependency; *pgxpool.Pool satisfies it.
// Declaring the interface here keeps this module free of pgx and easy to test with a fake.
type pinger interface {
	Ping(ctx context.Context) error
}

// Module serves /health (is the process alive?) and /health/ready (can it serve traffic?).
type Module struct {
	db pinger
}

// New creates the health module. db is checked by /health/ready.
func New(db pinger) *Module {
	return &Module{db: db}
}

// RegisterRoutes mounts the module's operations.
// Its signature must match server.Module exactly, or main.go won't compile.
func (m *Module) RegisterRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "health-check",
		Method:      http.MethodGet,
		Path:        "/health",
		Summary:     "Liveness: the server process is running",
		Tags:        []string{"health"},
		Metadata:    auth.Public(),
	}, m.check)

	huma.Register(api, huma.Operation{
		OperationID: "health-ready",
		Method:      http.MethodGet,
		Path:        "/health/ready",
		Summary:     "Readiness: the server can reach its database",
		Tags:        []string{"health"},
		Metadata:    auth.Public(),
		Errors:      []int{http.StatusServiceUnavailable},
	}, m.ready)
}

func (m *Module) check(_ context.Context, _ *struct{}) (*httpx.Response[checkResponse], error) {
	// Deliberately checks nothing else: if the DB is down, restarting this process
	// would not help, so liveness must stay green. Readiness covers dependencies.
	return httpx.OK(checkResponse{Status: "ok"}), nil
}

func (m *Module) ready(ctx context.Context, _ *struct{}) (*httpx.Response[checkResponse], error) {
	// Short timeout: a health probe that hangs is as bad as one that fails.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	if err := m.db.Ping(ctx); err != nil {
		// The client sees only the generic 503 message; the ping error is logged.
		return nil, apperror.ServiceUnavailable("database is not reachable").WithCause(err)
	}
	return httpx.OK(checkResponse{Status: "ready"}), nil
}
