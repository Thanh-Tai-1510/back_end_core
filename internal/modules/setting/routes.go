// Package setting manages app-wide key/value settings stored in the settings table.
//
// It is also the reference module of this template: it shows the full
// model → repository → service → dto → handler → routes layout. A project that
// does not need runtime settings can delete this folder, its migration and the
// setting.New line in main.go; nothing else depends on it.
package setting

import (
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform"
	"github.com/gin-gonic/gin"
)

// Module serves the /settings endpoints.
type Module struct {
	h *handler
}

// New creates the settings module from the shared dependencies.
// This is the only place the module's layers are wired together.
func New(deps platform.Deps) *Module {
	svc := &service{db: deps.DB}
	return &Module{h: &handler{svc: svc}}
}

// RegisterRoutes mounts the module's routes under /settings.
func (m *Module) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group("/settings")
	g.GET("", m.h.list)
	g.GET("/:key", m.h.get)
	g.POST("", m.h.create)
	g.PUT("/:key", m.h.update)
	g.DELETE("/:key", m.h.delete)
}
