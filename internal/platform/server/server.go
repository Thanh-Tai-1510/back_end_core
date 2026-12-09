// Package server builds the Gin engine and the http.Server. It knows no concrete
// module: modules arrive through the Module interface, and only main.go picks them.
package server

import (
	"log/slog"
	"net/http"
	"time"

	_ "github.com/Thanh-Tai-1510/back_end_core/docs" // registers generated swagger docs
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/middleware"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// maxBodyBytes caps every request body (1 MiB). JSON APIs rarely need more;
// an endpoint that accepts file uploads should get its own, larger limit.
const maxBodyBytes = 1 << 20

// Module is implemented by every business module.
// The server only knows this interface; main.go decides which modules to mount.
type Module interface {
	RegisterRoutes(r *gin.RouterGroup)
}

// New builds the Gin engine, mounts all modules under /api/v1
// and wraps it in an http.Server. It does not start listening.
func New(cfg *config.Config, l *slog.Logger, modules ...Module) *http.Server {
	// Use JSON field names in validation error messages.
	httpx.SetupValidator()

	// Must run before gin.New(): debug mode prints every route as it is registered.
	if cfg.App.IsProd() {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.HandleMethodNotAllowed = true

	// Only proxies listed in TRUSTED_PROXIES may set X-Forwarded-For. With an empty
	// list c.ClientIP() is the real TCP peer, so a client cannot fake its IP.
	// The list is validated in config.Load, so this call cannot fail.
	_ = r.SetTrustedProxies(cfg.App.TrustedProxies)

	// Order matters:
	//   RequestID       first, so every later step (and every log line) has the ID
	//   Logger          wraps everything below, so it also logs 500s written by Recover
	//   Recover         turns panics into a JSON 500
	//   SecurityHeaders on every response, including errors
	//   CORS            before BodyLimit, so a browser can read a 413 too
	//   BodyLimit       last, right before handlers read the body
	r.Use(
		middleware.RequestID(),
		middleware.Logger(l),
		middleware.Recover(l),
		middleware.SecurityHeaders(cfg.App.IsProd()),
		middleware.CORS(cfg.App.CORSAllowedOrigins),
		middleware.BodyLimit(maxBodyBytes),
	)

	r.NoRoute(func(c *gin.Context) {
		httpx.Error(c, apperror.NotFound("route not found"))
	})

	r.NoMethod(func(c *gin.Context) {
		httpx.Error(c, apperror.MethodNotAllowed("method not allowed"))
	})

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
		// Timeouts stop slow or stuck clients from holding connections forever.
		// ReadHeaderTimeout: time to send headers (slowloris protection).
		ReadHeaderTimeout: 5 * time.Second,
		// ReadTimeout: time to send the whole request, body included.
		ReadTimeout: 30 * time.Second,
		// WriteTimeout: time from the end of the request to the end of the response,
		// i.e. how long a handler may run. Work longer than this belongs in a background job.
		WriteTimeout: 60 * time.Second,
		// IdleTimeout: how long a keep-alive connection may sit unused.
		IdleTimeout: 120 * time.Second,
		// MaxHeaderBytes: 1 MiB of headers is far beyond any legitimate request.
		MaxHeaderBytes: 1 << 20,
	}
}
