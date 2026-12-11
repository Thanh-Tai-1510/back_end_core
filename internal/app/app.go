// Package app wires the processes: which modules exist and how the shared
// dependencies are opened. cmd/api and cmd/worker both use it, so they always run
// the same modules against the same resources.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/Thanh-Tai-1510/back_end_core/internal/modules/health"
	"github.com/Thanh-Tai-1510/back_end_core/internal/modules/setting"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/cache"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/database"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/jobs"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/storage"
	"github.com/riverqueue/river"
)

// RedisKeyPrefix namespaces this app's keys, so one Redis can serve several apps.
const RedisKeyPrefix = "app:"

// Modules is the only place modules are chosen: adding a module = one line here;
// removing one = delete its line and its folder.
func Modules(deps platform.Deps) []server.Module {
	return []server.Module{
		health.New(deps.DB),
		setting.New(deps), // reference module: delete if the project needs no runtime settings
	}
}

// Workers collects the job kinds of every module that has some.
func Workers(mods []server.Module) (*river.Workers, int) {
	w := river.NewWorkers()
	n := 0
	for _, m := range mods {
		if wm, ok := m.(jobs.WorkerModule); ok {
			wm.RegisterWorkers(w)
			n++
		}
	}
	return w, n
}

// Open connects every shared resource and returns the dependencies with an
// insert-only job client. close releases them in reverse order; call it last.
func Open(ctx context.Context, cfg *config.Config, l *slog.Logger) (deps platform.Deps, close func(), err error) {
	var closers []func()
	close = func() {
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
	}
	defer func() {
		if err != nil {
			close()
		}
	}()

	pool, err := database.Connect(ctx, cfg.DB, cfg.App.Location)
	if err != nil {
		return deps, close, fmt.Errorf("connect database: %w", err)
	}
	closers = append(closers, pool.Close)

	files, err := storage.NewLocal(cfg.Storage.LocalDir)
	if err != nil {
		return deps, close, err
	}
	closers = append(closers, func() { _ = files.Close() })

	rc, err := cache.Open(ctx, cfg.Redis.URL, RedisKeyPrefix, l)
	if err != nil {
		return deps, close, err
	}
	closers = append(closers, func() { _ = rc.Close() })

	jc, err := jobs.New(pool, jobs.Options{Log: l})
	if err != nil {
		return deps, close, err
	}

	return platform.Deps{
		Config: cfg, Log: l, DB: pool, Files: files,
		Cache: cache.NewCache(rc), Limiter: cache.NewLimiter(rc), Bus: cache.NewBus(rc),
		Jobs: jc,
	}, close, nil
}

// ErrNoWorkers is returned by the worker when no module has job kinds.
var ErrNoWorkers = errors.New("no module registers job workers")
