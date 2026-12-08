package health

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Module serves liveness checks. It owns no DB table,
// so it only needs routes.go and dto.go.
type Module struct{}

// New creates the health module.
func New() *Module {
	return &Module{}
}

// RegisterRoutes mounts the module's routes on the given group.
// Its signature must match server.Module exactly, or main.go won't compile.
func (m *Module) RegisterRoutes(r *gin.RouterGroup) {
	r.GET("/health", m.check)
}

// check godoc
// @Summary  Check that the server is alive
// @Tags     health
// @Produce  json
// @Success  200  {object}  object{data=checkResponse}
// @Router   /health [get]
func (m *Module) check(c *gin.Context) {
	// TODO: switch to httpx.OK once platform/httpx exists (rule 9).
	c.JSON(http.StatusOK, gin.H{"data": checkResponse{Status: "ok"}})
}
