// Package database owns the PostgreSQL connection pool and the transaction helper.
package database

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// statementTimeout must stay below server.WriteTimeout (60s), so the DB gives up
// before the HTTP layer does and the handler can still answer with a clean error.
// Migrations run through the migrate CLI, not this pool, so they are not affected.
const statementTimeout = "30s"

// DBTX is implemented by both *pgxpool.Pool and pgx.Tx, so the same
// repository method works inside or outside a transaction.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Connect creates a connection pool and verifies it with a ping,
// so the app fails at startup instead of on the first request.
// loc becomes the TimeZone of every connection, so timestamptz values come back
// with that offset (e.g. +07:00) and now() is evaluated in it.
func Connect(ctx context.Context, cfg config.DB, loc *time.Location) (*pgxpool.Pool, error) {
	poolCfg, err := PoolConfig(cfg, loc)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	// NewWithConfig connects lazily; Ping forces a real connection now.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		// Only host:port in the message, never the DSN (it holds the password).
		return nil, fmt.Errorf("ping database at %s: %w", net.JoinHostPort(cfg.PGHost, cfg.PGPort), err)
	}

	return pool, nil
}

// PoolConfig builds the pgx pool configuration without connecting. Tests and the
// worker reuse it so every process talks to PostgreSQL with the same settings.
func PoolConfig(cfg config.DB, loc *time.Location) (*pgxpool.Config, error) {
	addr := net.JoinHostPort(cfg.PGHost, cfg.PGPort)

	// Build the DSN with net/url so special characters in the password
	// (@, :, /, #) are escaped instead of breaking the connection string.
	dsn := (&url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(cfg.PGUser, cfg.PGPassword),
		Host:   addr,
		Path:   "/" + cfg.PGDatabase,
		// sslmode is validated in config.Load, so it is always a value pgx understands.
		RawQuery: url.Values{"sslmode": {cfg.PGSSLMode}}.Encode(),
	}).String()

	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}

	// Unqualified table names resolve to the first PG_SCHEMA entry that has them.
	// Entries are validated in config.Load (lowercase identifiers only).
	poolCfg.ConnConfig.RuntimeParams["search_path"] = strings.Join(cfg.PGSearchPath, ",")
	if loc != nil {
		poolCfg.ConnConfig.RuntimeParams["TimeZone"] = loc.String()
	}
	// PostgreSQL itself aborts any statement running longer than statementTimeout.
	// Needed because http.Server's WriteTimeout does NOT cancel the request context:
	// without this, a stuck query keeps holding a pool connection after the client gave up.
	poolCfg.ConnConfig.RuntimeParams["statement_timeout"] = statementTimeout

	poolCfg.MaxConns = cfg.PGMaxConns
	// Recycle connections so they survive DB restarts / failovers cleanly.
	poolCfg.MaxConnLifetime = time.Hour
	poolCfg.MaxConnIdleTime = 5 * time.Minute

	return poolCfg, nil
}

// WithTx runs fn in a transaction: it commits when fn returns nil and rolls back otherwise.
// Services call it (rule 7); repositories receive the tx as a DBTX.
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	// Always safe to defer: after a successful Commit, Rollback is a no-op.
	// It also covers early returns and panics inside fn.
	defer func() { _ = tx.Rollback(ctx) }()

	// Return fn's error unwrapped so an *apperror.AppError (e.g. NotFound)
	// still reaches httpx.Error with its original status.
	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}
