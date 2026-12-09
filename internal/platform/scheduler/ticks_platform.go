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
	TickReap   = "tick-reap"
	// TickPartitions reports the write gate of the DEFAULT partitions (F00-U67) every minute.
	TickPartitions = "tick-partitions"
	// TickPartitionsCreate is the scheduled owner job that creates partitions between deploys. It is not a tick of this package: it needs the owner
	// connection, so EventBridge Scheduler targets the migrate-profile function with this name (cmd/lambda) and `dq migrate partitions` is the same job elsewhere.
	TickPartitionsCreate = "tick-partitions-create"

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
	// Reap re-queues the running rows whose lease expired (queue.PG.Reap). It is required with Jobs: in SQS mode nothing else runs the reaper, and a
	// crashed claim would stay running for ever.
	Reap func(ctx context.Context) error
	// Partitions is the gate report of internal/platform/partitions/gate (gate.GateTick); nil registers no tick.
	Partitions func(ctx context.Context) error
}

// Platform returns tick-outbox and, when Jobs is set, tick-jobs, both every minute, for New. tick-jobs does its database work in the
// leader transaction (TxFrom), so no second connection is held.
func Platform(d PlatformDeps) ([]Tick, error) {
	if d.Outbox == nil {
		return nil, errors.New("scheduler: Platform needs an outbox sweep")
	}
	if d.Jobs != nil && d.Reap == nil {
		return nil, errors.New("scheduler: tick-jobs needs a reaper (PlatformDeps.Reap): SQS mode has no other one")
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
		ts = append(ts, Tick{Name: TickReap, Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error { return d.Reap(ctx) }})
	}
	if d.Partitions != nil {
		ts = append(ts, Tick{Name: TickPartitions, Cadence: time.Minute, Run: func(ctx context.Context, _ time.Time) error { return d.Partitions(ctx) }})
	}
	return ts, nil
}
