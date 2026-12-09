package setting

import (
	"context"
	"errors"
	"fmt"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Sentinel errors: the repository reports "not found" / "duplicate" and knows nothing
// about HTTP. The service decides which HTTP error each one becomes.
var (
	errNotFound  = errors.New("setting not found")
	errDuplicate = errors.New("setting already exists")
)

// uniqueViolation is PostgreSQL's SQLSTATE code for a duplicate key.
const uniqueViolation = "23505"

// columns is shared by every SELECT/RETURNING so scanSetting always matches the order.
// It is a constant, so concatenating it into SQL is safe; user input always goes through $1, $2...
const columns = "key, value, description, created_at, updated_at"

// repository holds no state: every method receives a DBTX, so the service chooses
// whether a call runs on the pool or inside a transaction.
type repository struct{}

// scanSetting reads one row in the order of columns.
func scanSetting(row pgx.Row) (setting, error) {
	var s setting
	err := row.Scan(&s.Key, &s.Value, &s.Description, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

func (repository) list(ctx context.Context, db database.DBTX, limit, offset int) ([]setting, error) {
	// ORDER BY makes pages stable: without it Postgres may return rows in any order,
	// and the same row could show up on two pages.
	rows, err := db.Query(ctx,
		"SELECT "+columns+" FROM settings ORDER BY key LIMIT $1 OFFSET $2", limit, offset)
	if err != nil {
		return nil, fmt.Errorf("query settings: %w", err)
	}

	// CollectRows scans every row, closes rows and checks rows.Err() for us.
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (setting, error) {
		return scanSetting(row)
	})
	if err != nil {
		return nil, fmt.Errorf("scan settings: %w", err)
	}
	return items, nil
}

func (repository) count(ctx context.Context, db database.DBTX) (int64, error) {
	var n int64
	if err := db.QueryRow(ctx, "SELECT count(*) FROM settings").Scan(&n); err != nil {
		return 0, fmt.Errorf("count settings: %w", err)
	}
	return n, nil
}

func (repository) get(ctx context.Context, db database.DBTX, key string) (setting, error) {
	s, err := scanSetting(db.QueryRow(ctx,
		"SELECT "+columns+" FROM settings WHERE key = $1", key))
	if errors.Is(err, pgx.ErrNoRows) {
		return setting{}, errNotFound
	}
	if err != nil {
		return setting{}, fmt.Errorf("get setting: %w", err)
	}
	return s, nil
}

func (repository) create(ctx context.Context, db database.DBTX, s setting) (setting, error) {
	// No "check if exists, then insert": two requests could both pass the check.
	// The PRIMARY KEY is the single source of truth; we translate its error instead.
	created, err := scanSetting(db.QueryRow(ctx,
		"INSERT INTO settings (key, value, description) VALUES ($1, $2, $3) RETURNING "+columns,
		s.Key, s.Value, s.Description))

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return setting{}, errDuplicate
	}
	if err != nil {
		return setting{}, fmt.Errorf("create setting: %w", err)
	}
	return created, nil
}

func (repository) update(ctx context.Context, db database.DBTX, s setting) (setting, error) {
	updated, err := scanSetting(db.QueryRow(ctx,
		"UPDATE settings SET value = $2, description = $3, updated_at = now() WHERE key = $1 RETURNING "+columns,
		s.Key, s.Value, s.Description))
	if errors.Is(err, pgx.ErrNoRows) {
		return setting{}, errNotFound
	}
	if err != nil {
		return setting{}, fmt.Errorf("update setting: %w", err)
	}
	return updated, nil
}

func (repository) delete(ctx context.Context, db database.DBTX, key string) error {
	tag, err := db.Exec(ctx, "DELETE FROM settings WHERE key = $1", key)
	if err != nil {
		return fmt.Errorf("delete setting: %w", err)
	}
	// DELETE on a missing key is not an SQL error; it just affects 0 rows.
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	return nil
}
