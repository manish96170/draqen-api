package rebind

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// Mover is issues.port.SystemMoveStatus (F06 2.1, row 02): the normal write path, gates bypassed, audited, actor system. OPEN: not merged.
type Mover interface {
	MoveStatus(ctx context.Context, tx db.Tx, issueIDs []uuid.UUID, to uuid.UUID, via string) (moved int, err error)
}

// StatusReader reads the live statuses of a workflow ordered by sort key.
type StatusReader interface {
	Statuses(ctx context.Context, q db.Querier, ws, workflow uuid.UUID) ([]*engine.Status, error)
}

// Store is what the job reads and writes.
type Store interface {
	// NextBatch lists up to limit issues of the (team, type) whose status is not a live status of toWorkflow.
	NextBatch(ctx context.Context, q db.Querier, ws, team, typ, toWorkflow uuid.UUID, limit int) ([]Issue, error)
	// Used lists the statuses outside toWorkflow that hold issues of the (team, type) with their counts.
	Used(ctx context.Context, q db.Querier, ws, team, typ, toWorkflow uuid.UUID) ([]Used, error)
	// Switch points the binding at to when it still points at from. switched is false when it already points at to; any other binding is
	// ErrBindingChanged. The team version moves with the binding.
	Switch(ctx context.Context, q db.Querier, ws, team, typ, from, to uuid.UUID) (b Binding, switched bool, err error)
}

// Emitter stages an event in the transaction (events.From(tx).Emit in production).
type Emitter interface {
	Emit(ctx context.Context, tx db.Tx, ev events.Event) error
}

// Bumper bumps config_epochs.workflow_epoch in the transaction (config.Bump in production).
type Bumper interface {
	Bump(ctx context.Context, tx db.Tx, ws uuid.UUID) error
}

// Enqueuer inserts the rebind job in the caller's transaction and returns its id.
type Enqueuer interface {
	Enqueue(ctx context.Context, tx db.Tx, p Payload) (uuid.UUID, error)
}
