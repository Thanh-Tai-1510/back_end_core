// Command api runs the HTTP API.
//
//	api           start the server
//	api openapi   print the OpenAPI 3.1 document (YAML) and exit; needs no database
package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/modules/health"
	"github.com/Thanh-Tai-1510/back_end_core/internal/modules/setting"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/cache"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/database"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/logger"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/metrics"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/storage"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/token"
)

// shutdownTimeout is how long in-flight requests get to finish after SIGTERM.
const shutdownTimeout = 15 * time.Second

// redisKeyPrefix namespaces this app's keys, so one Redis can serve several apps.
const redisKeyPrefix = "app:"

// API description shown in the OpenAPI document.
const (
	apiTitle   = "back_end_core API"
	apiVersion = "1.0.0"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "openapi" {
		if err := printOpenAPI(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	cfg, err := config.Load()
	if err != nil {
		// No logger yet: config decides which logger to build.
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// Every time.Time this process creates or reads from pgx uses APP_TIMEZONE.
	time.Local = cfg.App.Location

	l := logger.New(cfg.App.IsProd())

	// os.Exit lives only here, after run has returned and all its defers have run.
	if err := run(cfg, l); err != nil {
		l.Error("server stopped with error", "err", err)
		os.Exit(1)
	}
}

// modules is the only place modules are chosen: adding a module = one line here;
// removing one = delete its line and its folder. printOpenAPI uses the same list,
// so the published spec always matches what runs.
func modules(deps platform.Deps) []server.Module {
	return []server.Module{
		health.New(deps.DB),
		setting.New(deps), // reference module: delete if the project needs no runtime settings
	}
}

// authConfig decides who may call what. Until the auth module exists (P3) no user can
// sign in, so every operation declared with auth.Require answers 401. Internal routes
// accept delegation tokens when DELEGATION_PRIVATE_KEY is set (rule GO6).
func authConfig(cfg *config.Config) auth.Config {
	a := auth.Config{
		CookieName:     cfg.Auth.SessionCookieName,
		AllowedOrigins: cfg.App.CORSAllowedOrigins,
	}
	if d := cfg.Delegation; d.PrivateKey != nil {
		pub, _ := d.PrivateKey.Public().(ed25519.PublicKey)
		// Tokens are issued by and for this API: the agent presents them back here.
		a.Services = token.NewVerifier(d.Issuer, d.Issuer, nil, token.PublicKey{ID: d.KeyID, Key: pub})
	}
	return a
}

// run owns every resource that needs cleanup (signal handler, DB pool, servers),
// so its defers always run before main calls os.Exit — os.Exit skips defers.
func run(cfg *config.Config, l *slog.Logger) error {
	// ctx is cancelled on Ctrl+C (os.Interrupt) or SIGTERM (docker stop, k8s).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Passing ctx lets Ctrl+C abort a slow startup ping instead of waiting 5s.
	pool, err := database.Connect(ctx, cfg.DB, cfg.App.Location)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close() // runs after srv.Shutdown below (defers are LIFO)

	files, err := storage.NewLocal(cfg.Storage.LocalDir)
	if err != nil {
		return err
	}
	defer func() { _ = files.Close() }()

	rc, err := cache.Open(ctx, cfg.Redis.URL, redisKeyPrefix, l)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()

	reg := metrics.New()
	deps := platform.Deps{
		Config: cfg, Log: l, DB: pool, Files: files,
		Cache: cache.NewCache(rc), Limiter: cache.NewLimiter(rc), Bus: cache.NewBus(rc),
	}

	api, err := server.New(server.Options{
		Config: cfg, Log: l, Metrics: reg, Auth: authConfig(cfg),
		Title: apiTitle, Version: apiVersion,
	}, modules(deps)...)
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}
	srv := api.Server

	if cfg.App.MetricsPort != "" {
		ms := reg.Server(cfg.App.MetricsPort)
		go metrics.Serve(ms, l)
		defer func() { _ = ms.Close() }()
	}

	// ListenAndServe blocks until the server stops, so it runs in its own goroutine.
	// Buffer 1: the goroutine can always send and exit, even if nobody reads (no leak).
	errCh := make(chan error, 1)
	go func() {
		l.Info("server started", "port", cfg.App.HTTPPort)
		errCh <- srv.ListenAndServe()
	}()

	// Wait for whichever comes first.
	select {
	case err := <-errCh:
		// Server died on its own before any signal, e.g. port already in use.
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
		l.Info("shutdown signal received, draining in-flight requests")
	}

	// Must be shorter than the orchestrator's grace period (docker-compose
	// stop_grace_period: 20s, Kubernetes default: 30s), or the process is SIGKILLed mid-drain.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	// Shutdown stops accepting connections and waits for active requests to finish.
	// Open SSE streams see their request context cancelled and end on their own.
	// Only then does the deferred pool.Close run, so no request loses its DB mid-query.
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	l.Info("server stopped")
	return nil
}

// printOpenAPI writes the OpenAPI document to stdout. Modules are built with empty
// dependencies: registering routes must never touch them (rule: no I/O in New).
func printOpenAPI() error {
	cfg := &config.Config{App: config.App{Env: "dev"}, Auth: config.Auth{SessionCookieName: "session"}}
	l := slog.New(slog.DiscardHandler)
	b, err := server.OpenAPIYAML(server.Options{
		Config: cfg, Log: l, Title: apiTitle, Version: apiVersion,
	}, modules(platform.Deps{Config: cfg, Log: l})...)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(b)
	return err
}
