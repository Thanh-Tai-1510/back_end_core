package setting

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/jobs"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/storage"
	"github.com/riverqueue/river"
)

// This file is the reference for background work (rule GO7): the operation only
// enqueues a job and answers 202 with its id; the worker process does the work.

// exportArgs is the job's payload, stored as JSON in river.river_job. Keep it small
// (ids, not data) and never rename Kind: queued jobs of the old kind would be orphaned.
type exportArgs struct {
	RequestedBy string `json:"requested_by,omitempty"`
}

func (exportArgs) Kind() string { return "settings.export" }

// InsertOpts: at most one export per minute, however often the button is pressed.
func (exportArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByPeriod: time.Minute}}
}

// exportWorker writes every setting as JSON to storage under exports/settings/<job id>.json.
// It is idempotent: a retry overwrites the same key.
type exportWorker struct {
	river.WorkerDefaults[exportArgs]
	svc   *service
	files storage.Storage
}

// Timeout bounds one attempt of this kind (the default is jobs.DefaultTimeout).
func (w *exportWorker) Timeout(*river.Job[exportArgs]) time.Duration { return time.Minute }

func (w *exportWorker) Work(ctx context.Context, job *river.Job[exportArgs]) error {
	items, _, err := w.svc.list(ctx, 10_000, 0)
	if err != nil {
		return err // retried with backoff
	}
	b, err := json.Marshal(items)
	if err != nil {
		return jobs.Permanent(err) // retrying cannot fix this
	}
	key := "exports/settings/" + strconv.FormatInt(job.ID, 10) + ".json"
	if _, err := w.files.Put(ctx, key, bytes.NewReader(b), int64(len(b)), "application/json"); err != nil {
		return fmt.Errorf("store export: %w", err)
	}
	return nil
}

func (h *handler) export(ctx context.Context, _ *struct{}) (*httpx.Response[jobs.Accepted], error) {
	id, err := h.svc.enqueueExport(ctx)
	if err != nil {
		return nil, err
	}
	return httpx.OK(jobs.Accepted{JobID: id}), nil
}

func (s *service) enqueueExport(ctx context.Context) (int64, error) {
	res, err := s.jobs.Insert(ctx, exportArgs{}, nil)
	if err != nil {
		return 0, fmt.Errorf("enqueue export: %w", err)
	}
	return res.Job.ID, nil
}
