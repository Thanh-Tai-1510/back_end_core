// Package health serves liveness and readiness checks for load balancers,
// Docker and Kubernetes. It owns no DB table, so it only needs routes.go and dto.go.
package health

import (
	"context"
	"fmt"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/gin-gonic/gin"
)

// pinger is all health needs from the database; *pgxpool.Pool satisfies it.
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

// RegisterRoutes mounts the module's routes on the given group.
// Its signature must match server.Module exactly, or main.go won't compile.
func (m *Module) RegisterRoutes(r *gin.RouterGroup) {
	r.GET("/health", m.check)
	r.GET("/health/ready", m.ready)
}

// check godoc
// @Summary  Liveness: the server process is running
// @Tags     health
// @Produce  json
// @Success  200  {object}  object{data=checkResponse}
// @Router   /health [get]
func (m *Module) check(c *gin.Context) {
	// Deliberately checks nothing else: if the DB is down, restarting this process
	// would not help, so liveness must stay green. Readiness covers dependencies.
	httpx.OK(c, checkResponse{Status: "ok"})
}

// ready godoc
// @Summary  Readiness: the server can reach its database
// @Tags     health
// @Produce  json
// @Success  200  {object}  object{data=checkResponse}
// @Failure  503  {object}  object{error=object{code=string,message=string}}
// @Router   /health/ready [get]
func (m *Module) ready(c *gin.Context) {
	// Short timeout: a health probe that hangs is as bad as one that fails.
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	if err := m.db.Ping(ctx); err != nil {
		// The client sees only the generic 503 message; the wrapped ping error
		// goes to the log through c.Error inside httpx.Error.
		httpx.Error(c, fmt.Errorf("%w: %w", apperror.ServiceUnavailable("database is not reachable"), err))
		return
	}
	httpx.OK(c, checkResponse{Status: "ready"})
}
