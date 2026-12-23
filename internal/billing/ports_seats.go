package billing

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// The ports of the seat service. Postgres adapters are a follow-up; the transaction rides in ctx (the events dispatcher and the job runner open
// one per workspace), so no method takes a pgx.Tx and every fake is a plain map.

// SeatCounter is identity.CountSeats (F01 3.9).
type SeatCounter interface {
	CountSeats(ctx context.Context, ws uuid.UUID) (SeatCounts, error)
}

// SeatSettingsStore reads and writes the seat policy (workspace_plans.seat_policy and seat_weights).
type SeatSettingsStore interface {
	Settings(ctx context.Context, ws uuid.UUID) (SeatSettings, error)
	SetSettings(ctx context.Context, ws uuid.UUID, s SeatSettings) error
}

// SeatStore is billing_events and seat_snapshots.
type SeatStore interface {
	// AppendAtHead is ONE atomic operation per workspace: it takes the workspace ledger lock, returns found=true without calling build when the
	// idempotency key exists, else reads the head, calls build(head) (which may count seats), inserts the row it returns and releases the lock.
	// The head read and the insert can never be separated by another writer. A build error aborts with nothing written.
	AppendAtHead(ctx context.Context, ws uuid.UUID, key string, build func(head LedgerHead) (LedgerRow, error)) (AppendResult, error)
	LedgerByKey(ctx context.Context, ws uuid.UUID, key string) (LedgerRow, bool, error)
	// Head is a plain read of the newest row (no lock); writers use AppendAtHead.
	Head(ctx context.Context, ws uuid.UUID) (LedgerHead, error)
	// PeakBetween is the largest seats_after of the seat rows with from <= occurred_at < to (0 when none).
	PeakBetween(ctx context.Context, ws uuid.UUID, from, to time.Time) (Seats, error)
	// PutSnapshot upserts (workspace, day); on conflict it overwrites the counts and keeps the greater peak,
	// except a PolicyChanged snapshot, which replaces the peak too.
	PutSnapshot(ctx context.Context, s Snapshot) error
	// Snapshots lists the snapshots with from <= day <= to, ordered by day.
	Snapshots(ctx context.Context, ws uuid.UUID, from, to time.Time) ([]SnapDay, error)
	// SettleTrueup moves the pending true-up row to applied (ref set) or skipped.
	SettleTrueup(ctx context.Context, ws uuid.UUID, key, status, ref string) error
}

// SeatSubscriptions reads the subscription mirror.
type SeatSubscriptions interface {
	// Subscription returns ErrNotFound when the workspace has no live subscription.
	Subscription(ctx context.Context, ws uuid.UUID) (SeatSubscription, error)
	// QuantityAtPeriodStart is Q0 of RULE-20: the seat quantity of the seat line of the period's first invoice, else the mirror quantity at that start.
	QuantityAtPeriodStart(ctx context.Context, ws uuid.UUID, start time.Time) (int, error)
}

// SeatConfig reads instance_config.
type SeatConfig interface {
	TrueupBasis(ctx context.Context) (string, error)
	CreditRemovedSeats(ctx context.Context) (bool, error)
	// Hosted is false on a licensed deployment: true-up and quantity sync are hosted only (RULE-19, RULE-20).
	Hosted(ctx context.Context) (bool, error)
}

// SeatEventOut is an event staged through the outbox in the caller's transaction.
type SeatEventOut struct {
	Workspace uuid.UUID
	Type, Key string
	Payload   any
}

// SeatEvents stages seat.changed and billing.trueup_applied.
type SeatEvents interface {
	Emit(ctx context.Context, ev SeatEventOut) error
}

// SeatJobs enqueues a job; a queued job with the same dedupe key absorbs the call (debounce).
type SeatJobs interface {
	Enqueue(ctx context.Context, kind string, ws uuid.UUID, payload any, dedupe string, delay time.Duration) error
}

// SeatGauges writes the usage gauges seats_active and seats_billed.
type SeatGauges interface {
	SetGauge(ctx context.Context, ws uuid.UUID, metric string, v int64) error
}

// DailyRuns is daily_job_runs: Claim returns true for the first caller of (job, workspace, day).
type DailyRuns interface {
	Claim(ctx context.Context, job string, ws uuid.UUID, day time.Time) (bool, error)
}
