// Package server builds the Gin engine, the huma API on top of it, and the http.Server.
// It knows no concrete module: modules arrive through the Module interface, and only
// main.go picks them.
package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/metrics"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/middleware"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/sse"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"
)

// BasePath prefixes every operation (rule 10).
const BasePath = "/api/v1"

// WriteTimeout is how long a normal handler may take to answer (rule GO7).
// Streams are not cut by it: the SSE helper extends the deadline on every write.
const WriteTimeout = 60 * time.Second

// Module is implemented by every business module.
// The server only knows this interface; main.go decides which modules to mount.
type Module interface {
	RegisterRoutes(api huma.API)
}

// Options are the inputs of New besides the modules.
type Options struct {
	Config  *config.Config
	Log     *slog.Logger
	Metrics *metrics.Registry // nil = no HTTP metrics
	Auth    auth.Config       // who may call what; see package auth
	Title   string            // OpenAPI title
	Version string            // OpenAPI version
}

// API is the built server: the huma API (for its OpenAPI document) and the http.Server.
type API struct {
	Huma   huma.API
	Server *http.Server
}

// New builds the Gin engine and the huma API, mounts all modules under /api/v1
// and wraps it in an http.Server. It does not start listening. It fails if an
// operation was registered without an access declaration (rule GO5).
func New(opts Options, modules ...Module) (*API, error) {
	cfg := opts.Config
	httpx.Setup()

	// Must run before gin.New(): debug mode prints every route as it is registered.
	if cfg.App.IsProd() {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.HandleMethodNotAllowed = true
	// Uploads are streamed by the upload helper; this only bounds Gin's own form parsing.
	r.MaxMultipartMemory = 8 << 20

	// Only proxies listed in TRUSTED_PROXIES may set X-Forwarded-For. With an empty
	// list c.ClientIP() is the real TCP peer, so a client cannot fake its IP.
	// The list is validated in config.Load, so this call cannot fail.
	_ = r.SetTrustedProxies(cfg.App.TrustedProxies)

	// Order matters:
	//   RequestID       first, so every later step (and every log line) has the ID
	//   Logger          wraps everything below, so it also logs 500s written by Recover
	//   Metrics         sees the final status of every request
	//   Recover         turns panics into a JSON 500
	//   SecurityHeaders on every response, including errors
	//   CORS            last, so a browser can read error responses too
	// Body size limits are per operation (huma MaxBodyBytes), not global: an upload
	// operation needs a bigger limit than a JSON one.
	// shuttingDown is closed when http.Server.Shutdown starts; SSE streams watch it.
	shuttingDown := make(chan struct{})
	chain := []gin.HandlerFunc{
		middleware.RequestID(),
		middleware.Logger(opts.Log),
		func(c *gin.Context) {
			c.Request = c.Request.WithContext(sse.WithShutdown(c.Request.Context(), shuttingDown))
			c.Next()
		},
	}
	if opts.Metrics != nil {
		chain = append(chain, opts.Metrics.Middleware())
	}
	chain = append(chain,
		middleware.Recover(opts.Log),
		middleware.SecurityHeaders(cfg.App.IsProd()),
		middleware.CORS(cfg.App.CORSAllowedOrigins),
	)
	r.Use(chain...)

	r.NoRoute(func(c *gin.Context) {
		httpx.AbortGin(c, apperror.NotFound("route not found"))
	})
	r.NoMethod(func(c *gin.Context) {
		httpx.AbortGin(c, apperror.MethodNotAllowed("method not allowed"))
	})

	api := humagin.NewWithGroup(r, r.Group(BasePath), humaConfig(opts))
	api.UseMiddleware(auth.Middleware(api, opts.Auth))

	for _, m := range modules {
		m.RegisterRoutes(api)
	}
	if err := auth.CheckDeclared(api.OpenAPI()); err != nil {
		return nil, err
	}

	srv := &http.Server{
		Addr:    ":" + cfg.App.HTTPPort,
		Handler: r,
		// Timeouts stop slow or stuck clients from holding connections forever.
		// ReadHeaderTimeout: time to send headers (slowloris protection).
		ReadHeaderTimeout: 5 * time.Second,
		// No server-wide ReadTimeout: huma sets a body deadline per operation
		// (BodyReadTimeout), so a large upload can get more time than a JSON call.
		// WriteTimeout: see the constant.
		WriteTimeout: WriteTimeout,
		// IdleTimeout: how long a keep-alive connection may sit unused.
		IdleTimeout: 120 * time.Second,
		// MaxHeaderBytes: 1 MiB of headers is far beyond any legitimate request.
		MaxHeaderBytes: 1 << 20,
	}
	srv.RegisterOnShutdown(func() { close(shuttingDown) })

	return &API{Huma: api, Server: srv}, nil
}

// humaConfig sets the API description, error model and docs endpoints.
func humaConfig(opts Options) huma.Config {
	title, version := opts.Title, opts.Version
	if title == "" {
		title = "back_end_core API"
	}
	if version == "" {
		version = "1.0.0"
	}
	hc := huma.DefaultConfig(title, version)
	hc.Servers = []*huma.Server{{URL: BasePath}}
	// JSON only: one wire format keeps clients and tests simple.
	hc.Formats = map[string]huma.Format{
		"application/json": huma.DefaultJSONFormat,
		"json":             huma.DefaultJSONFormat,
	}
	hc.Components.SecuritySchemes = auth.SecuritySchemes(opts.Config.Auth.SessionCookieName)
	hc.Transformers = append(hc.Transformers, httpx.ErrorTransformer)
	hc.OnAddOperation = append(hc.OnAddOperation, auth.DocumentSecurity)
	// The $schema link points clients at /schemas; not needed and it leaks internals.
	hc.CreateHooks = nil

	if opts.Config.App.IsProd() {
		// API docs are a map of the attack surface: never serve them in prod.
		// The spec is still generated at build time: `go run ./cmd/api openapi`.
		hc.DocsPath = ""
		hc.OpenAPIPath = ""
		hc.SchemasPath = ""
	}
	return hc
}

// OpenAPIYAML builds the API with the given modules and returns its OpenAPI 3.1
// document, without touching the network or the database.
func OpenAPIYAML(opts Options, modules ...Module) ([]byte, error) {
	// The document goes to stdout: Gin's debug route listing must not mix into it.
	gin.SetMode(gin.ReleaseMode)
	a, err := New(opts, modules...)
	if err != nil {
		return nil, err
	}
	b, err := a.Huma.OpenAPI().YAML()
	if err != nil {
		return nil, fmt.Errorf("render openapi: %w", err)
	}
	return b, nil
}
