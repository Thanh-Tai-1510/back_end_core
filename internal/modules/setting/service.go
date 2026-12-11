package setting

import (
	"context"
	"errors"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/jobs"
	"github.com/jackc/pgx/v5/pgxpool"
)

// service holds the business rules and maps entities to DTOs (rule 12).
// It never imports gin (rule 4): it only sees context.Context and plain structs.
//
// No database.WithTx here: every operation is a single SQL statement, which is
// already atomic. Use WithTx when one operation needs several writes that must
// succeed or fail together.
type service struct {
	db   *pgxpool.Pool
	repo repository
	jobs *jobs.Client // insert-only in the api process
}

func (s *service) list(ctx context.Context, limit, offset int) ([]settingResponse, int64, error) {
	total, err := s.repo.count(ctx, s.db)
	if err != nil {
		return nil, 0, err
	}
	items, err := s.repo.list(ctx, s.db, limit, offset)
	if err != nil {
		return nil, 0, err
	}

	out := make([]settingResponse, 0, len(items))
	for _, it := range items {
		out = append(out, toResponse(it))
	}
	return out, total, nil
}

func (s *service) get(ctx context.Context, key string) (settingResponse, error) {
	st, err := s.repo.get(ctx, s.db, key)
	if err != nil {
		return settingResponse{}, mapErr(err)
	}
	return toResponse(st), nil
}

func (s *service) create(ctx context.Context, req createSettingRequest) (settingResponse, error) {
	st, err := s.repo.create(ctx, s.db, setting{Key: req.Key, Value: req.Value, Description: req.Description})
	if err != nil {
		return settingResponse{}, mapErr(err)
	}
	return toResponse(st), nil
}

func (s *service) update(ctx context.Context, key string, req updateSettingRequest) (settingResponse, error) {
	st, err := s.repo.update(ctx, s.db, setting{Key: key, Value: req.Value, Description: req.Description})
	if err != nil {
		return settingResponse{}, mapErr(err)
	}
	return toResponse(st), nil
}

func (s *service) delete(ctx context.Context, key string) error {
	return mapErr(s.repo.delete(ctx, s.db, key))
}

// toResponse is the only place an entity becomes a DTO, so a renamed DB column
// never leaks into the API.
func toResponse(st setting) settingResponse {
	//nolint:staticcheck // S1016: a field-by-field copy keeps DB and API shapes free to diverge.
	return settingResponse{
		Key:         st.Key,
		Value:       st.Value,
		Description: st.Description,
		CreatedAt:   st.CreatedAt,
		UpdatedAt:   st.UpdatedAt,
	}
}

// mapErr turns repository sentinels into client-facing AppErrors. Any other error stays
// a plain error: httpx.Error answers a generic 500 and the logger records the real cause.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNotFound):
		return apperror.NotFound("setting not found")
	case errors.Is(err, errDuplicate):
		return apperror.Conflict("setting already exists")
	default:
		return err
	}
}
