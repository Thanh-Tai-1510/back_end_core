package setting

import (
	"context"
	"errors"
	"fmt"

	"github.com/Thanh-Tai-1510/back_end_core/internal/modules/setting/queries"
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

// q is the sqlc-generated code for queries.sql. It holds no state.
var q = queries.New()

// repository wraps the generated queries: it maps rows to the module's entity and
// database errors to sentinels. Every method receives a DBTX, so the service chooses
// whether a call runs on the pool or inside a transaction.
type repository struct{}

func (repository) list(ctx context.Context, db database.DBTX, limit, offset int) ([]setting, error) {
	rows, err := q.ListSettings(ctx, db, queries.ListSettingsParams{Limit: int32(limit), Offset: int32(offset)}) //nolint:gosec // bounded by PageQuery
	if err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	out := make([]setting, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

func (repository) count(ctx context.Context, db database.DBTX) (int64, error) {
	n, err := q.CountSettings(ctx, db)
	if err != nil {
		return 0, fmt.Errorf("count settings: %w", err)
	}
	return n, nil
}

func (repository) get(ctx context.Context, db database.DBTX, key string) (setting, error) {
	r, err := q.GetSetting(ctx, db, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return setting{}, errNotFound
	}
	if err != nil {
		return setting{}, fmt.Errorf("get setting: %w", err)
	}
	return fromRow(r), nil
}

func (repository) create(ctx context.Context, db database.DBTX, s setting) (setting, error) {
	r, err := q.CreateSetting(ctx, db, queries.CreateSettingParams{Key: s.Key, Value: s.Value, Description: s.Description})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return setting{}, errDuplicate
	}
	if err != nil {
		return setting{}, fmt.Errorf("create setting: %w", err)
	}
	return fromRow(r), nil
}

func (repository) update(ctx context.Context, db database.DBTX, s setting) (setting, error) {
	r, err := q.UpdateSetting(ctx, db, queries.UpdateSettingParams{Key: s.Key, Value: s.Value, Description: s.Description})
	if errors.Is(err, pgx.ErrNoRows) {
		return setting{}, errNotFound
	}
	if err != nil {
		return setting{}, fmt.Errorf("update setting: %w", err)
	}
	return fromRow(r), nil
}

func (repository) delete(ctx context.Context, db database.DBTX, key string) error {
	n, err := q.DeleteSetting(ctx, db, key)
	if err != nil {
		return fmt.Errorf("delete setting: %w", err)
	}
	// DELETE on a missing key is not an SQL error; it just affects 0 rows.
	if n == 0 {
		return errNotFound
	}
	return nil
}

// fromRow keeps generated types inside the repository: the service only sees setting.
func fromRow(r queries.Setting) setting {
	return setting{Key: r.Key, Value: r.Value, Description: r.Description, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}
