// Package dbtest gives integration tests a real, migrated PostgreSQL (rule GO19).
//
// One container starts per test binary; it is migrated once into a template
// database, and every New call gets a fresh copy of that template (CREATE DATABASE
// ... TEMPLATE takes milliseconds), so tests never see each other's rows.
//
// Integration tests carry the build tag "integration" and need Docker:
//
//	go test -tags integration ./...
package dbtest

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/database"
	"github.com/Thanh-Tai-1510/back_end_core/migrations"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // migrate driver "pgx5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Image is the same PostgreSQL as docker/docker-compose.yml.
const Image = "postgres:17-alpine"

const (
	user     = "test"
	password = "test"
	template = "migrated"
)

// SearchPath is the search_path test pools use, like PG_SCHEMA in production.
var SearchPath = []string{"public"}

var (
	once    sync.Once
	baseCfg config.DB
	admin   *pgx.Conn
	adminMu sync.Mutex
	initErr error
)

// New returns a pool on a fresh, fully migrated database. It is closed and dropped
// when the test ends.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	cfg := NewConfig(t)
	loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	pool, err := database.Connect(context.Background(), cfg, loc)
	if err != nil {
		t.Fatalf("dbtest: connect: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// NewConfig creates a fresh database and returns its config, for tests that open
// their own pools (e.g. to simulate a process restart).
func NewConfig(t testing.TB) config.DB {
	t.Helper()
	once.Do(start)
	if initErr != nil {
		t.Fatalf("dbtest: %v", initErr)
	}

	name := "t_" + strings.ToLower(rand.Text()[:12])
	exec(t, fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", name, template))
	t.Cleanup(func() {
		adminMu.Lock()
		defer adminMu.Unlock()
		_, _ = admin.Exec(context.Background(), fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name))
	})

	cfg := baseCfg
	cfg.PGDatabase = name
	return cfg
}

func exec(t testing.TB, sql string) {
	t.Helper()
	adminMu.Lock()
	defer adminMu.Unlock()
	if _, err := admin.Exec(context.Background(), sql); err != nil {
		t.Fatalf("dbtest: %s: %v", sql, err)
	}
}

// start runs the container, migrates the template database and keeps an admin
// connection. The container is removed by testcontainers' reaper after the run.
func start() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	c, err := postgres.Run(ctx, Image,
		postgres.WithDatabase(template),
		postgres.WithUsername(user),
		postgres.WithPassword(password),
		// fsync off: tests do not need crash safety, and it makes them much faster.
		testcontainers.WithCmd("postgres", "-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "full_page_writes=off"),
		testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(time.Minute)),
	)
	if err != nil {
		initErr = fmt.Errorf("start postgres (is Docker running?): %w", err)
		return
	}
	host, err := c.Host(ctx)
	if err != nil {
		initErr = err
		return
	}
	port, err := c.MappedPort(ctx, "5432/tcp")
	if err != nil {
		initErr = err
		return
	}
	baseCfg = config.DB{
		PGUser: user, PGPassword: password, PGHost: host, PGPort: port.Port(),
		PGDatabase: template, PGSearchPath: SearchPath, PGSSLMode: "disable", PGMaxConns: 10,
	}

	if err := migrateUp(baseCfg); err != nil {
		initErr = err
		return
	}

	// Connect to the "postgres" database: a template must have no connections.
	adminCfg := baseCfg
	adminCfg.PGDatabase = "postgres"
	pc, err := database.PoolConfig(adminCfg, nil)
	if err != nil {
		initErr = err
		return
	}
	admin, err = pgx.ConnectConfig(ctx, pc.ConnConfig)
	if err != nil {
		initErr = fmt.Errorf("admin connection: %w", err)
	}
}

func migrateUp(cfg config.DB) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	url := fmt.Sprintf("pgx5://%s:%s@%s:%s/%s?sslmode=disable", cfg.PGUser, cfg.PGPassword, cfg.PGHost, cfg.PGPort, cfg.PGDatabase)
	m, err := migrate.NewWithSourceInstance("iofs", src, url)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}
