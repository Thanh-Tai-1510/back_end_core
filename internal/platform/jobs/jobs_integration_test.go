//go:build integration

package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/database"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/database/dbtest"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/jobs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type flakyArgs struct{}

func (flakyArgs) Kind() string { return "test.flaky" }

// flakyWorker blocks on its first attempt until cancelled (a deploy stops the
// worker mid-job) and succeeds on any later attempt.
type flakyWorker struct {
	river.WorkerDefaults[flakyArgs]
	started chan struct{}
	done    chan int
}

func (w *flakyWorker) Work(ctx context.Context, job *river.Job[flakyArgs]) error {
	if job.Attempt == 1 {
		close(w.started)
		<-ctx.Done()
		return ctx.Err()
	}
	w.done <- job.Attempt
	return nil
}

// retryNow makes retries immediate so the test does not wait for backoff.
type retryNow struct{}

func (retryNow) NextRetry(*rivertype.JobRow) time.Time { return time.Now() }

func client(t *testing.T, pool *pgxpool.Pool, w *flakyWorker, rescueAfter time.Duration) *jobs.Client {
	t.Helper()
	workers := river.NewWorkers()
	river.AddWorker(workers, w)
	c, err := jobs.New(pool, jobs.Options{
		Log: slog.New(slog.DiscardHandler), Workers: workers, Concurrency: 2,
		RetryPolicy: retryNow{}, RescueAfter: rescueAfter, JobTimeout: rescueAfter,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestJobSurvivesWorkerRestart is the G1 criterion: a job interrupted by a worker
// shutdown runs again, to completion, on the next worker process.
func TestJobSurvivesWorkerRestart(t *testing.T) {
	ctx := context.Background()
	cfg := dbtest.NewConfig(t)
	loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")

	// Process 1: starts the job, then is stopped mid-job.
	pool1, err := database.Connect(ctx, cfg, loc)
	if err != nil {
		t.Fatal(err)
	}
	w := &flakyWorker{started: make(chan struct{}), done: make(chan int, 1)}
	c1 := client(t, pool1, w, 0)
	if err := c1.Start(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := c1.Insert(ctx, flakyArgs{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.started:
	case <-time.After(15 * time.Second):
		t.Fatal("job never started")
	}
	stopCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c1.StopAndCancel(stopCtx); err != nil {
		t.Fatal(err)
	}
	pool1.Close()

	// Process 2: a fresh pool and client pick the job up again.
	pool2, err := database.Connect(ctx, cfg, loc)
	if err != nil {
		t.Fatal(err)
	}
	defer pool2.Close()
	c2 := client(t, pool2, w, 0)
	if err := c2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c2.Stop(ctx) }()

	select {
	case attempt := <-w.done:
		if attempt != 2 {
			t.Errorf("completed on attempt %d, want 2", attempt)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("job was not retried after the restart")
	}
	waitState(t, c2, res.Job.ID, rivertype.JobStateCompleted)
}

// TestCrashedJobIsRescued: a worker killed with no chance to update the job
// (kill -9, OOM) leaves it "running"; the rescuer makes it retryable again.
func TestCrashedJobIsRescued(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)

	w := &flakyWorker{started: make(chan struct{}), done: make(chan int, 1)}
	close(w.started) // attempt 1 is simulated below, never run
	insertOnly, err := jobs.New(pool, jobs.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	res, err := insertOnly.Insert(ctx, flakyArgs{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// What a dead worker leaves behind: running, attempt 1, started long ago.
	if _, err := pool.Exec(ctx, `UPDATE river.river_job
		SET state = 'running', attempt = 1, attempted_at = now() - interval '1 hour'
		WHERE id = $1`, res.Job.ID); err != nil {
		t.Fatal(err)
	}

	c := client(t, pool, w, time.Second)
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Stop(ctx) }()

	select {
	case <-w.done:
	case <-time.After(60 * time.Second): // leader election + first rescuer tick
		t.Fatal("stuck job was not rescued")
	}
	waitState(t, c, res.Job.ID, rivertype.JobStateCompleted)
}

func TestPermanentErrorIsNotRetried(t *testing.T) {
	if !jobs.IsPermanent(jobs.Permanent(errors.New("bad input"))) {
		t.Error("Permanent error not recognised")
	}
}

func waitState(t *testing.T, c *jobs.Client, id int64, want rivertype.JobState) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		job, err := c.JobGet(context.Background(), id)
		if err == nil && job.State == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %d state = %v (err %v), want %s", id, job, err, want)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
