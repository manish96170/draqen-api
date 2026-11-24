package scheduler

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Platform ticks owned by F00 (jobs-and-schedulers section 5). The other ticks of events.md section 6 belong to their feature units.
const (
	TickOutbox = "tick-outbox"
	TickJobs   = "tick-jobs"

	jobsBatch  = 500
	jobsLoops  = 20
	jobsMinAge = "30 seconds"
)

// PendingJob is the lifecycle view of a queued job; the system role never reads the payload.
type PendingJob struct {
	ID        uuid.UUID
	Workspace uuid.UUID
	Queue     string
	Kind      string
	GroupKey  string
}

// Dispatcher publishes one job to the external queue (SQS mode, U15). It must be idempotent: a crash before the mark republishes it.
type Dispatcher func(ctx context.Context, j PendingJob) error

// PlatformDeps wires the platform ticks. Outbox is the relay sweep (U13) and is required. Jobs is nil in container mode, where the jobs
// table is the queue itself and there is nothing to republish.
type PlatformDeps struct {
	Outbox func(ctx context.Context) error
	Jobs   Dispatcher
}

// RegisterPlatform registers tick-outbox and, when Jobs is set, tick-jobs, both every minute.
func RegisterPlatform(q db.DB, d PlatformDeps) error {
	if q == nil || d.Outbox == nil {
		return errors.New("scheduler: RegisterPlatform needs a database and an outbox sweep")
	}
	Register(Tick{Name: TickOutbox, Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error { return d.Outbox(ctx) }})
	if d.Jobs != nil {
		Register(Tick{Name: TickJobs, Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error {
			return republish(ctx, q, d.Jobs)
		}})
	}
	return nil
}

// The age test and the mark use the database clock, not the process clock. FOR UPDATE SKIP LOCKED keeps two sweeps apart.
const (
	pendingSQL = `SELECT id, workspace_id, queue, kind, coalesce(group_key, '') FROM jobs
  WHERE state = 'queued' AND dispatched_at IS NULL AND created_at < now() - $2::interval
  ORDER BY created_at, id LIMIT $1 FOR UPDATE SKIP LOCKED`
	markSQL = `UPDATE jobs SET dispatched_at = now() WHERE id = ANY($1) AND dispatched_at IS NULL`
)

// republish sends at most jobsLoops*jobsBatch rows per run; a dispatch error keeps the marks of the jobs already sent and stops.
func republish(ctx context.Context, q db.DB, send Dispatcher) error {
	for range jobsLoops {
		n, err := republishBatch(ctx, q, send)
		if err != nil || n < jobsBatch {
			return err
		}
	}
	return nil
}

func republishBatch(ctx context.Context, q db.DB, send Dispatcher) (n int, first error) {
	err := q.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error {
		n, first = 0, nil
		jobs, err := pending(ctx, tx)
		if err != nil {
			return err
		}
		n = len(jobs)
		sent := make([]uuid.UUID, 0, n)
		for _, j := range jobs {
			if first = send(ctx, j); first != nil {
				break
			}
			sent = append(sent, j.ID)
		}
		if len(sent) == 0 {
			return nil
		}
		_, err = execSQL(ctx, tx, markSQL, sent)
		return err
	})
	if err != nil {
		return 0, err
	}
	return n, first
}

func pending(ctx context.Context, tx db.Tx) ([]PendingJob, error) {
	b := &pgx.Batch{}
	b.Queue(pendingSQL, jobsBatch, jobsMinAge)
	br := tx.SendBatch(ctx, b)
	defer br.Close()
	rows, err := br.Query()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []PendingJob
	for rows.Next() {
		var j PendingJob
		var ws *uuid.UUID
		if err := rows.Scan(&j.ID, &ws, &j.Queue, &j.Kind, &j.GroupKey); err != nil {
			return nil, err
		}
		if ws != nil {
			j.Workspace = *ws
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}
