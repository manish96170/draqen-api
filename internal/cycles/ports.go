package cycles

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Service is the public interface of this module (F11 2.2). Callers open the tenant transaction (db.WithTx or db.Read with the actor in ctx) and
// pass it; the workspace is the actor's. Every method authorizes the actor itself (cycle.read or cycle.manage on the team of the cycle), so there
// is no unauthenticated path. CompletePreview, Complete, UndoCompletion (F11-03), Snapshots, PutCapacity, CapacityStatus and EnsureReviewDoc are
// added by their units.
type Service interface {
	Get(ctx context.Context, q db.Querier, id uuid.UUID) (Cycle, error)
	List(ctx context.Context, q db.Querier, in ListQuery) (Page[Cycle], error)
	// Create allocates the next number of the team under the team lock and rejects an overlap with another cycle (RULE-1 to RULE-3).
	Create(ctx context.Context, tx db.Tx, in CreateInput) (Result, error)
	// Update applies the patch under the row lock (RULE-4).
	Update(ctx context.Context, tx db.Tx, id uuid.UUID, in UpdateInput) (Result, error)
	// Delete soft-deletes a cycle that never started and holds no issues (RULE-5).
	Delete(ctx context.Context, tx db.Tx, id uuid.UUID) error
	// CompletePreview pages the unfinished issues of the cycle the caller may see, with the suggested target (cycle.complete on the team).
	CompletePreview(ctx context.Context, q db.Querier, id uuid.UUID, first int, after string) (Preview, error)
	// Complete completes the cycle under the row lock (RULE-9, RULE-11): the unfinished issues move in this transaction up to SyncLimit, above it a
	// planning.cycle_rollover job is queued. ErrCompleted when the cycle is already completed or its job runs (a double click).
	Complete(ctx context.Context, tx db.Tx, id uuid.UUID, in CompleteInput) (CompleteResult, error)
	// CapacityStatus lists the capacity rows of the cycle with the planned load and RULE-17 applied (cycle.read on the team).
	CapacityStatus(ctx context.Context, q db.Querier, id uuid.UUID) (CapacityList, error)
	// PutCapacity upserts rows all or nothing (cycle.capacity.edit, own_only RULE-18) and stages one capacity.updated per changed row.
	PutCapacity(ctx context.Context, tx db.Tx, id uuid.UUID, in []CapacityInput) (CapacityResult, error)
}

// Store is the cycles table access. Every call runs on the querier of a tenant transaction the caller opened (db.WithTx or db.Read with the
// workspace set), so RLS isolates the workspace; ws is still named in every statement. State is computed against now, taken from the clock of ctx.
type Store interface {
	Get(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Cycle, error)
	List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery) (Page[Cycle], error)
	Insert(ctx context.Context, q db.Querier, in NewCycle) (Cycle, error)
	// Lock reads the cycle with FOR UPDATE; it serialises complete, undo and tick on one cycle (RULE-9).
	Lock(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Cycle, error)
	// Update applies p when the stored version equals expected, bumps version, and returns the row (ErrVersionConflict otherwise).
	Update(ctx context.Context, q db.Querier, ws, id uuid.UUID, expected int, p Patch) (Cycle, error)
	// NextNumber returns max(number)+1 for the team; the caller holds the team lock (LockTeam, RULE-3).
	NextNumber(ctx context.Context, q db.Querier, ws, team uuid.UUID) (int, error)
	// InsertNumbered is Insert inside a savepoint: ErrNumberTaken leaves the transaction usable so the caller may take a fresh number (RULE-3).
	InsertNumbered(ctx context.Context, q db.Querier, in NewCycle) (Cycle, error)
	// LockTeam takes the transaction-scoped advisory lock of the team's cycles; creates, date edits and the tick of one team serialise on it.
	LockTeam(ctx context.Context, q db.Querier, team uuid.UUID) error
	// FindOverlap returns a live cycle of the team (not except) whose span plus cooldown meets [from, to).
	FindOverlap(ctx context.Context, q db.Querier, ws, team uuid.UUID, from, to time.Time, except uuid.UUID) (uuid.UUID, bool, error)
	// IssueCount counts the issues that still point at the cycle, whoever may see them (an integrity check, not a listing).
	IssueCount(ctx context.Context, q db.Querier, ws, id uuid.UUID) (int, error)
	// SoftDelete sets deleted_at and bumps the version; ErrNotFound when the cycle is not live.
	SoftDelete(ctx context.Context, q db.Querier, ws, id uuid.UUID) error
	// LiveCounts counts the issues of the cycle under the viewer predicate of the actor (RULE-30), in the unit of the cycle.
	LiveCounts(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, c Cycle) (Counters, error)
	// TeamVisible reports whether the team is visible to the user (a private team only to its members).
	TeamVisible(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (bool, error)
}

// Events stages the cycle.* events on the unit of tx. The sync id is allocated by the pre-commit hook of the transaction (the last allocation,
// lock order step 8); a caller reads it with SyncOf after the transaction committed.
type Events interface {
	Emit(ctx context.Context, tx db.Tx, ev events.Event) error
}

// Policy resolves the settings that govern one team (RULE-1, RULE-2).
type Policy interface {
	Team(ctx context.Context, q db.Querier, ws, team uuid.UUID) (TeamPolicy, error)
}
