//go:build integration

package setting

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/database/dbtest"
)

// TestServiceAgainstPostgres runs the repository's real SQL (rule GO19).
func TestServiceAgainstPostgres(t *testing.T) {
	ctx := context.Background()
	svc := &service{db: dbtest.New(t)}

	created, err := svc.create(ctx, createSettingRequest{Key: "site_name", Value: "FN", Description: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if created.CreatedAt.IsZero() || created.CreatedAt.Location().String() != "Asia/Ho_Chi_Minh" {
		t.Errorf("created_at = %v, want a time in Asia/Ho_Chi_Minh", created.CreatedAt)
	}

	if _, err := svc.create(ctx, createSettingRequest{Key: "site_name", Value: "x"}); status(err) != http.StatusConflict {
		t.Errorf("duplicate create: %v, want 409", err)
	}

	updated, err := svc.update(ctx, "site_name", updateSettingRequest{Value: "FN v2"})
	if err != nil || updated.Value != "FN v2" || updated.Description != "" {
		t.Errorf("update = %+v, %v (PUT must clear an omitted description)", updated, err)
	}

	items, total, err := svc.list(ctx, 20, 0)
	if err != nil || total != 1 || len(items) != 1 {
		t.Errorf("list = %d items, total %d, %v", len(items), total, err)
	}

	if err := svc.delete(ctx, "site_name"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.get(ctx, "site_name"); status(err) != http.StatusNotFound {
		t.Errorf("get after delete: %v, want 404", err)
	}
	if err := svc.delete(ctx, "site_name"); status(err) != http.StatusNotFound {
		t.Errorf("second delete: %v, want 404", err)
	}
}

func status(err error) int {
	var ae *apperror.AppError
	if errors.As(err, &ae) {
		return ae.Status
	}
	return 0
}
