package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Service is the public interface of this module (F11 2.2). F11-01 declares the read side; Create, Update, Delete (F11-02), CompletePreview,
// Complete, UndoCompletion (F11-03), Snapshots, PutCapacity, CapacityStatus and EnsureReviewDoc are added by their units.
type Service interface {
	Get(ctx context.Context, id uuid.UUID) (Cycle, error)
	List(ctx context.Context, q ListQuery) (Page[Cycle], error)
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
	// NextNumber returns max(number)+1 for the team; the caller holds the team advisory lock (RULE-3).
	NextNumber(ctx context.Context, q db.Querier, ws, team uuid.UUID) (int, error)
}
