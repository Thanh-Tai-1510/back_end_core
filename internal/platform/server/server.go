package server

import (
	"net/http"
	"time"

	_ "github.com/Thanh-Tai-1510/back_end_core/docs" // registers generated swagger docs
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// Module is implemented by every business module.
// The server only knows this interface; main.go decides which modules to mount.
type Module interface {
	RegisterRoutes(r *gin.RouterGroup)
}

// New builds the Gin engine, mounts all modules under /api/v1
// and wraps it in an http.Server. It does not start listening.
func New(cfg *config.Config, modules ...Module) *http.Server {
	// Use JSON field names in validation error messages.
	httpx.SetupValidator()

	// Must run before gin.New(): debug mode prints every route as it is registered.
	if cfg.App.IsProd() {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.HandleMethodNotAllowed = true

	r.NoRoute(func(c *gin.Context) {
		httpx.Error(c, apperror.NotFound("route not found"))
	})

	r.NoMethod(func(c *gin.Context) {
		httpx.Error(c, apperror.MethodNotAllowed("method not allowed"))
	})

	r.Use(gin.Recovery())

	// Swagger UI is for development only; never expose API docs in prod.
	if !cfg.App.IsProd() {
		r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	api := r.Group("/api/v1")

	for _, m := range modules {
		m.RegisterRoutes(api)
	}

	return &http.Server{
		Addr:    ":" + cfg.App.HTTPPort,
		Handler: r,
		// Caps how long a client may take to send headers (slowloris protection).
		ReadHeaderTimeout: 5 * time.Second,
	}
}
