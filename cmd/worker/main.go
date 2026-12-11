// Command worker runs background jobs (River). Run as many as needed: jobs are
// claimed with row locks, so two workers never run the same job at once.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/app"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/jobs"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/logger"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/metrics"
)

// softStop is how long running jobs get to finish after SIGTERM. Jobs still running
// then are cancelled; River retries them, so they must be idempotent. Keep it below
// the orchestrator's grace period (docker-compose stop_grace_period).
const softStop = 15 * time.Second

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	time.Local = cfg.App.Location
	l := logger.New(cfg.App.IsProd()).With("process", "worker")

	if err := run(cfg, l); err != nil {
		l.Error("worker stopped with error", "err", err)
		os.Exit(1)
	}
}

func run(cfg *config.Config, l *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	deps, closeDeps, err := app.Open(ctx, cfg, l)
	if err != nil {
		return err
	}
	defer closeDeps()

	// Modules get the insert-only client in deps (to enqueue follow-up jobs);
	// the runner below is a second client that owns the workers.
	workers, n := app.Workers(app.Modules(deps))
	if n == 0 {
		return app.ErrNoWorkers
	}
	runner, err := jobs.New(deps.DB, jobs.Options{Log: l, Workers: workers, Concurrency: cfg.Worker.Concurrency})
	if err != nil {
		return err
	}

	if cfg.App.MetricsPort != "" {
		ms := metrics.New().Server(cfg.App.MetricsPort)
		go metrics.Serve(ms, l)
		defer func() { _ = ms.Close() }()
	}

	// Start must not use ctx: cancelling it would hard-stop jobs before softStop.
	if err := runner.Start(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("start jobs: %w", err)
	}
	l.Info("worker started", "concurrency", cfg.Worker.Concurrency)

	<-ctx.Done()
	l.Info("shutdown signal received, finishing running jobs", "timeout", softStop)

	softCtx, cancel := context.WithTimeout(context.Background(), softStop)
	defer cancel()
	if err := runner.Stop(softCtx); err != nil {
		if !errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("stop jobs: %w", err)
		}
		l.Warn("jobs still running after soft stop, cancelling them (they will be retried)")
		hardCtx, cancelHard := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelHard()
		if err := runner.StopAndCancel(hardCtx); err != nil {
			return fmt.Errorf("cancel jobs: %w", err)
		}
	}
	l.Info("worker stopped")
	return nil
}
