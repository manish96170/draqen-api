package lifecycle

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// Store reads and writes the workflows row and what depends on it. Every call runs on the querier of a tenant transaction.
type Store interface {
	// Row reads the workflow; lock takes FOR NO KEY UPDATE.
	Row(ctx context.Context, q db.Querier, ws, wf uuid.UUID, lock bool) (Row, bool, error)
	Usage(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (Usage, error)
	// Bindings counts the team_issue_types rows and live team defaults that use the workflow (RULE-30).
	Bindings(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (int, error)
	// SetArchived sets (or clears, with nil) archived_at and returns the new row version.
	SetArchived(ctx context.Context, q db.Querier, ws, wf uuid.UUID, at *time.Time) (int, error)
	Draft(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (Draft, bool, error)
	GateTypes(ctx context.Context, q db.Querier) ([]GateType, error)
}

// Live is publish.PgStore.Live.
type Live interface {
	Live(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (draft.Doc, publish.LiveInfo, error)
}

// Drafts is the part of publish.PgStore that finds the draft of a workflow.
type Drafts interface {
	Exists(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (bool, error)
	LatestDraft(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (publish.DraftRef, bool, error)
	LockLatestDraft(ctx context.Context, tx db.Tx, ws, wf uuid.UUID) (publish.DraftRef, bool, error)
}

// Config is the part of config.Service the lifecycle uses.
type Config interface {
	Discard(ctx context.Context, tx db.Tx, id, by uuid.UUID) error
	Validate(ctx context.Context, tx db.Tx, id uuid.UUID) (config.Validation, error)
}

// Registry says whether the gate registry implements a gate type (gates.Registry through Known).
type Registry interface{ Known(key string) bool }

// Emitter stages an event in the transaction (events.From(tx).Emit in production).
type Emitter interface {
	Emit(ctx context.Context, tx db.Tx, ev events.Event) error
}

// Entitlements is the plan check of the gate type availability.
type Entitlements interface {
	Has(ctx context.Context, ws uuid.UUID, key string) bool
}
