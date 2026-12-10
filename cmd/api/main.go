package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/modules/health"
	"github.com/Thanh-Tai-1510/back_end_core/internal/modules/setting"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/database"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/logger"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server"
)

// shutdownTimeout is how long in-flight requests get to finish after SIGTERM.
const shutdownTimeout = 15 * time.Second

// @title        back_end_core API
// @version      1.0
// @description  REST API built on the back_end_core template
// @BasePath     /api/v1
func main() {
	cfg, err := config.Load()
	if err != nil {
		// No logger yet: config decides which logger to build.
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	l := logger.New(cfg.App.IsProd())

	// os.Exit lives only here, after run has returned and all its defers have run.
	if err := run(cfg, l); err != nil {
		l.Error("server stopped with error", "err", err)
		os.Exit(1)
	}
}

// run owns every resource that needs cleanup (signal handler, DB pool, server),
// so its defers always run before main calls os.Exit — os.Exit skips defers.
func run(cfg *config.Config, l *slog.Logger) error {
	// ctx is cancelled on Ctrl+C (os.Interrupt) or SIGTERM (docker stop, k8s).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Passing ctx lets Ctrl+C abort a slow startup ping instead of waiting 5s.
	pool, err := database.Connect(ctx, cfg.DB)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close() // runs after srv.Shutdown below (defers are LIFO)

	// deps is what modules with a DB receive. This is the only place modules are chosen:
	// adding a module = one line here; removing one = delete its line and its folder.
	deps := platform.Deps{Config: cfg, Log: l, DB: pool}

	srv := server.New(cfg, l,
		health.New(pool),
		setting.New(deps), // reference module: delete if the project needs no runtime settings
	)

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
	// Only then does the deferred pool.Close run, so no request loses its DB mid-query.
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}

	l.Info("server stopped")
	return nil
}
