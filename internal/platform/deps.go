// Package platform holds the shared dependencies handed to every business module.
package platform

import (
	"log/slog"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/cache"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/jobs"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/storage"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps is what each module's New(deps) receives.
// Only modules and main.go import this package; platform sub-packages never do (rule 3).
type Deps struct {
	Config *config.Config
	Log    *slog.Logger
	DB     *pgxpool.Pool
	// Files is where uploaded and generated files live (rule GO27: keys, never paths).
	Files storage.Storage
	// Cache, Limiter and Bus use Redis when configured and fall back when it is
	// down (rule GO25). Never store anything there that exists nowhere else.
	Cache   *cache.Cache
	Limiter *cache.Limiter
	Bus     *cache.Bus
	// Jobs enqueues background work (rule GO7). In the api process it only inserts;
	// the worker process runs the jobs. Nil when generating the OpenAPI document.
	Jobs *jobs.Client
}
