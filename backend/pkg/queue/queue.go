// Package queue is KaNtemba360's background job queue.
//
// Modules depend only on the Queue interface and the Job type here. The
// implementation is River (https://riverqueue.com), which keeps jobs in
// Postgres: no extra server, and a job enqueued with EnqueueTx is only
// visible once the surrounding transaction commits. Swapping in Redis
// Streams or NATS later means a new implementation of Queue and Registry.
package queue

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"gorm.io/gorm"
)

// Job is the payload of a background job. Kind names the job type and must be
// unique and stable, e.g. "shops.shop_created". The struct is stored as JSON.
type Job interface {
	Kind() string
}

// Options tune how a job is enqueued. The zero value is fine for most jobs.
type Options struct {
	Queue       string        // defaults to "default"
	Delay       time.Duration // run no earlier than now+Delay
	MaxAttempts int           // defaults to River's 25
	// UniqueFor drops a duplicate job with the same kind and args enqueued
	// within this period (for example a webhook Meta sends twice).
	UniqueFor time.Duration
}

// Queue enqueues jobs. It lives on global.App.
type Queue interface {
	// Enqueue adds a job straight away.
	Enqueue(ctx context.Context, job Job, opts *Options) error
	// EnqueueTx adds a job inside a GORM transaction (the tx given to
	// db.Transaction). The job only exists if that transaction commits.
	EnqueueTx(ctx context.Context, tx *gorm.DB, job Job, opts *Options) error
}

// ErrNotInTransaction is returned by EnqueueTx when tx isn't a transaction.
var ErrNotInTransaction = errors.New("queue: EnqueueTx needs a *gorm.DB inside db.Transaction")

// RiverQueue is the River-backed Queue. It only inserts; jobs are worked by
// the worker binary (see Registry and NewWorkerClient).
type RiverQueue struct {
	client *river.Client[*sql.Tx]
}

// NewRiverQueue creates an insert-only River client over the same *sql.DB
// that GORM uses.
func NewRiverQueue(sqlDB *sql.DB) (*RiverQueue, error) {
	client, err := river.NewClient(riverdatabasesql.New(sqlDB), &river.Config{})
	if err != nil {
		return nil, err
	}
	return &RiverQueue{client: client}, nil
}

// Enqueue implements Queue.
func (q *RiverQueue) Enqueue(ctx context.Context, job Job, opts *Options) error {
	_, err := q.client.Insert(ctx, job, insertOpts(opts))
	return err
}

// EnqueueTx implements Queue.
func (q *RiverQueue) EnqueueTx(ctx context.Context, tx *gorm.DB, job Job, opts *Options) error {
	sqlTx, ok := tx.Statement.ConnPool.(*sql.Tx)
	if !ok {
		return ErrNotInTransaction
	}
	_, err := q.client.InsertTx(ctx, sqlTx, job, insertOpts(opts))
	return err
}

func insertOpts(o *Options) *river.InsertOpts {
	if o == nil {
		return nil
	}
	opts := &river.InsertOpts{Queue: o.Queue, MaxAttempts: o.MaxAttempts}
	if o.Delay > 0 {
		opts.ScheduledAt = time.Now().Add(o.Delay)
	}
	if o.UniqueFor > 0 {
		opts.UniqueOpts = river.UniqueOpts{ByArgs: true, ByPeriod: o.UniqueFor}
	}
	return opts
}

var _ Queue = (*RiverQueue)(nil)

// FailedJob is a job that used up its attempts and was set aside.
type FailedJob struct {
	ID          int64     `json:"id"`
	Kind        string    `json:"kind"`
	Attempts    int       `json:"attempts"`
	LastError   string    `json:"last_error"`
	FinalizedAt time.Time `json:"finalized_at"`
}

// Failed lists set-aside jobs, newest first. Their arguments are left out,
// since they can hold customers' messages.
func Failed(platform *gorm.DB, limit int) ([]FailedJob, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	jobs := []FailedJob{}
	err := platform.Raw(`SELECT id, kind, attempt AS attempts,
			COALESCE(errors[array_length(errors, 1)]->>'error', '') AS last_error, finalized_at
		FROM river_job WHERE state = 'discarded' ORDER BY finalized_at DESC LIMIT ?`, limit).Scan(&jobs).Error
	return jobs, err
}

// FailedSince counts set-aside jobs by kind since t.
func FailedSince(platform *gorm.DB, t time.Time) (map[string]int, error) {
	var rows []struct {
		Kind string
		N    int
	}
	if err := platform.Raw(`SELECT kind, count(*) AS n FROM river_job
		WHERE state = 'discarded' AND finalized_at > ? GROUP BY kind`, t).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, r := range rows {
		out[r.Kind] = r.N
	}
	return out, nil
}

// Retry puts a set-aside job back in the queue to run now.
func (q *RiverQueue) Retry(ctx context.Context, id int64) error {
	_, err := q.client.JobRetry(ctx, id)
	return err
}
