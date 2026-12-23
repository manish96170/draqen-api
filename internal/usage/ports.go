package usage

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Store is the usage_counters port (F25 8.3). The Postgres adapter is a follow-up; this unit is tested against fakes.
type Store interface {
	// Apply merges rows (counter adds, gauge sets) in ONE transaction, in the order given, and returns the stored rows after the merge.
	Apply(ctx context.Context, rows []Row) ([]Stored, error)
	// ApplyTx is Apply inside the caller's transaction (the exact path of RULE-8).
	ApplyTx(ctx context.Context, tx pgx.Tx, rows []Row) ([]Stored, error)
	// SetGauge overwrites one gauge value inside the caller's transaction and returns the stored row.
	SetGauge(ctx context.Context, tx pgx.Tx, row Row) (Stored, error)
	// Total is the stored value of one cell (dimension "" is the plan total). For a gauge metric it is the value of the latest row whose
	// period is at or before the given one (RULE-9: gauges have no period reset).
	Total(ctx context.Context, ws uuid.UUID, period time.Time, metric, dim string) (int64, error)
}

// Crossings is the usage_events plus outbox port. Record MUST be idempotent on (workspace, resource key, period, kind): it inserts the usage_events row
// (unique key, ON CONFLICT DO NOTHING) and stages the event in the same transaction, and returns true only when the row was inserted, so only that
// caller emitted. A nil tx means the adapter opens its own transaction.
type Crossings interface {
	Record(ctx context.Context, tx pgx.Tx, c Crossing) (bool, error)
	// Reached lists the limit_reached crossings of a period that have no limit_cleared yet.
	Reached(ctx context.Context, period time.Time) ([]Crossing, error)
}

// RuleResumer resumes the rules paused by a plan limit (06 3.5.1). It must be idempotent.
type RuleResumer interface {
	ResumePlanLimit(ctx context.Context, ws uuid.UUID) error
}

// Meter is the public interface of F25 2.2.
type Meter interface {
	Add(ws uuid.UUID, metric, dim string, n int64)                                    // buffered metrics only; rule_evaluations is refused (counted as dropped)
	AddExact(ctx context.Context, tx pgx.Tx, ws uuid.UUID, dim string, n int64) error // rule_evaluations, RULE-8
	SetGauge(ctx context.Context, tx pgx.Tx, ws uuid.UUID, metric, dim string, v int64) error
	Read(ctx context.Context, ws uuid.UUID, metric, dim string) (Reading, error)
	Check(ctx context.Context, ws uuid.UUID, metric string, add int64) (Decision, error)
}
