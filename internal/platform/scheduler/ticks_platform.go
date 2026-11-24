package scheduler

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Platform ticks owned by F00 (jobs-and-schedulers section 5). The other ticks of events.md section 6 belong to their feature units.
const (
	TickOutbox = "tick-outbox"
	TickJobs   = "tick-jobs"

	jobsBatch   = 200
	jobsLoops   = 20 // jobs-and-schedulers.md section 2: at most 20 loops per run
	jobsFailMax = 5
	jobsScan    = 2000
	jobsMinAge  = "30 seconds"
)

// PendingJob is the lifecycle view of a queued job; the system role never reads the payload.
type PendingJob struct {
	ID        uuid.UUID
	Workspace uuid.UUID
	Queue     string
	Kind      string
	GroupKey  string
}

// Dispatcher publishes one job to the external queue (SQS mode, U15). The publish is at-least-once: it must be idempotent (a crash or a
// lost leader before the mark republishes the job).
type Dispatcher func(ctx context.Context, j PendingJob) error

// PlatformDeps wires the platform ticks. Outbox is the relay sweep (U13) and is required. Jobs is nil in container mode, where the jobs
// table is the queue itself and there is nothing to republish.
type PlatformDeps struct {
	Outbox func(ctx context.Context) error
	Jobs   Dispatcher
}

// Platform returns tick-outbox and, when Jobs is set, tick-jobs, both every minute, for New. tick-jobs does its database work in the
// leader transaction (TxFrom), so no second connection is held.
func Platform(d PlatformDeps) ([]Tick, error) {
	if d.Outbox == nil {
		return nil, errors.New("scheduler: Platform needs an outbox sweep")
	}
	ts := []Tick{{Name: TickOutbox, Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error { return d.Outbox(ctx) }}}
	if d.Jobs != nil {
		ts = append(ts, Tick{Name: TickJobs, Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error {
			tx, ok := TxFrom(ctx)
			if !ok {
				return ErrNoTx
			}
			return republish(ctx, tx, d.Jobs)
		}})
	}
	return ts, nil
}
