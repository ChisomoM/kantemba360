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
