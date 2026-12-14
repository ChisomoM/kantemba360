package queue

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// Registry collects job handlers. Modules add theirs with Handle; the worker
// binary builds a client from the registry.
type Registry struct {
	workers  *river.Workers
	kinds    []string
	periodic []*river.PeriodicJob
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{workers: river.NewWorkers()}
}

// Kinds lists the registered job kinds.
func (r *Registry) Kinds() []string { return append([]string(nil), r.kinds...) }

// Handle registers fn as the handler for jobs of type T. Return an error to
// have the job retried with backoff; return nil when it's done.
func Handle[T Job](r *Registry, fn func(ctx context.Context, job T) error) {
	river.AddWorker(r.workers, river.WorkFunc(func(ctx context.Context, j *river.Job[T]) error {
		ctx = context.WithValue(ctx, attemptKey{}, attempt{n: j.Attempt, max: j.MaxAttempts})
		return fn(ctx, j.Args)
	}))
	var zero T
	r.kinds = append(r.kinds, zero.Kind())
}

// Every enqueues the job that make returns once every interval, and once
// when the worker starts. With several workers running, only the elected
// leader enqueues it. The job needs its own handler (Handle).
func (r *Registry) Every(interval time.Duration, make func() Job) {
	r.periodic = append(r.periodic, river.NewPeriodicJob(
		river.PeriodicInterval(interval),
		func() (river.JobArgs, *river.InsertOpts) { return make(), nil },
		&river.PeriodicJobOpts{RunOnStart: true},
	))
}

type attemptKey struct{}

type attempt struct{ n, max int }

// LastAttempt reports whether the running job will not be retried if it
// fails, so a handler can record the failure for good. It is false outside
// a job.
func LastAttempt(ctx context.Context) bool {
	a, ok := ctx.Value(attemptKey{}).(attempt)
	return ok && a.max > 0 && a.n >= a.max
}

// WorkerConfig tunes the worker.
type WorkerConfig struct {
	Concurrency int // jobs run at once on the default queue; defaults to 10
	Logger      *slog.Logger
}

// NewWorkerClient builds the River client that works jobs. Call Start to begin
// and Stop to finish running jobs and exit.
func NewWorkerClient(pool *pgxpool.Pool, r *Registry, cfg WorkerConfig) (*river.Client[pgx.Tx], error) {
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 10
	}
	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: cfg.Concurrency}},
		Workers:      r.workers,
		PeriodicJobs: r.periodic,
		Logger:       cfg.Logger,
		// Jobs are enqueued by the API through database/sql, which can't
		// wake the worker, so the worker looks for new jobs often. A customer
		// waits on two jobs per reply (handle the message, send the answer).
		FetchCooldown:     50 * time.Millisecond,
		FetchPollInterval: 200 * time.Millisecond,
	})
}
