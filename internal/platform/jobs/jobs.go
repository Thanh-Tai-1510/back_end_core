// Package jobs runs background work on River, a job queue stored in Postgres
// (schema "river"). Rule GO7: an operation that may outlive the request timeout
// inserts a job, answers 202 with the job id, and the worker process does the work.
//
// A job is enqueued in the same transaction as the data it refers to
// (InsertTx), so a job never runs for a row that was rolled back, and a committed
// row never misses its job. Jobs survive restarts: a job interrupted by a shutdown is
// retried, and one whose worker crashed is rescued after RescueAfter.
//
// Workers must be idempotent: River runs a job at least once, not exactly once.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

// Schema holds River's tables (created by migrations/0002_river.up.sql).
const Schema = "river"

// Defaults for every job; a job kind may override them with InsertOpts or Timeout.
const (
	// DefaultTimeout bounds one attempt. Long jobs (OCR of a 300-page PDF) set
	// their own Timeout() on the worker.
	DefaultTimeout = 10 * time.Minute
	// MaxAttempts before a job is discarded (about 3 days with River's backoff).
	MaxAttempts = 10
	// RescueAfter is when a job still "running" is assumed lost with its worker
	// (crash, OOM, kill -9) and made retryable. Must exceed the longest job timeout.
	RescueAfter = time.Hour
)

// Client inserts jobs and, in the worker process, runs them.
type Client = river.Client[pgx.Tx]

// Accepted is the body of a 202 answer for work handed to a job.
type Accepted struct {
	JobID int64 `json:"job_id" example:"1024"`
}

// WorkerModule is implemented by modules that own job kinds.
type WorkerModule interface {
	RegisterWorkers(w *river.Workers)
}

// Options configures a client.
type Options struct {
	Log *slog.Logger
	// Workers is nil for an insert-only client (the api process).
	Workers *river.Workers
	// Concurrency is the number of jobs the default queue runs at once.
	Concurrency int
	// Periodic jobs, e.g. nightly cleanups. Only the elected leader schedules them.
	Periodic []*river.PeriodicJob
	// RetryPolicy replaces River's exponential backoff (tests).
	RetryPolicy river.ClientRetryPolicy
	// RescueAfter overrides RescueAfter (tests). River requires it to be at least
	// the job timeout, so set JobTimeout too when lowering it.
	RescueAfter time.Duration
	// JobTimeout overrides DefaultTimeout (tests).
	JobTimeout time.Duration
}

// New builds a River client on pool. Start it with Start only in the worker process.
func New(pool *pgxpool.Pool, o Options) (*Client, error) {
	cfg := &river.Config{
		Schema:                      Schema,
		Logger:                      o.Log,
		JobTimeout:                  DefaultTimeout,
		MaxAttempts:                 MaxAttempts,
		RescueStuckJobsAfter:        RescueAfter,
		RetryPolicy:                 o.RetryPolicy,
		CompletedJobRetentionPeriod: 24 * time.Hour,
		DiscardedJobRetentionPeriod: 30 * 24 * time.Hour, // kept for investigation
		ErrorHandler:                &errorHandler{log: o.Log},
		PeriodicJobs:                o.Periodic,
	}
	if o.RescueAfter > 0 {
		cfg.RescueStuckJobsAfter = o.RescueAfter
	}
	if o.JobTimeout > 0 {
		cfg.JobTimeout = o.JobTimeout
	}
	if o.Workers != nil {
		if o.Concurrency <= 0 {
			o.Concurrency = 10
		}
		cfg.Workers = o.Workers
		cfg.Queues = map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: o.Concurrency}}
	}
	c, err := river.NewClient(riverpgxv5.New(pool), cfg)
	if err != nil {
		return nil, fmt.Errorf("jobs: new client: %w", err)
	}
	return c, nil
}

// errorHandler logs failed attempts with the job's identity. River retries them.
type errorHandler struct{ log *slog.Logger }

func (h *errorHandler) HandleError(_ context.Context, job *rivertype.JobRow, err error) *river.ErrorHandlerResult {
	lvl := slog.LevelWarn
	if job.Attempt >= job.MaxAttempts {
		lvl = slog.LevelError // last attempt: the job is discarded
	}
	h.log.Log(context.Background(), lvl, "job attempt failed",
		"job_id", job.ID, "kind", job.Kind, "attempt", job.Attempt, "max_attempts", job.MaxAttempts, "err", err)
	return nil
}

func (h *errorHandler) HandlePanic(_ context.Context, job *rivertype.JobRow, panicVal any, trace string) *river.ErrorHandlerResult {
	h.log.Error("job panicked", "job_id", job.ID, "kind", job.Kind, "attempt", job.Attempt,
		"panic", fmt.Sprint(panicVal), "trace", trace)
	return nil
}

// Permanent marks err as not worth retrying (bad input, row deleted): the job is
// discarded at once instead of being retried for days.
func Permanent(err error) error {
	return river.JobCancel(err)
}

// IsPermanent reports whether err was wrapped by Permanent.
func IsPermanent(err error) bool {
	var c *rivertype.JobCancelError
	return errors.As(err, &c)
}
