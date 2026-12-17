package workflowhttp

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/lifecycle"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// Lifecycle is *lifecycle.Service.
type Lifecycle interface {
	Get(ctx context.Context, q db.Querier, actor reqctx.Actor, wf uuid.UUID, withDraft bool) (lifecycle.View, error)
	Archive(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) (lifecycle.View, error)
	Restore(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) (lifecycle.View, error)
	Discard(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) error
	Validate(ctx context.Context, tx db.Tx, actor reqctx.Actor, wf uuid.UUID) (config.Validation, error)
	ValidateDraft(ctx context.Context, tx db.Tx, id uuid.UUID) (config.Validation, error)
	GateTypes(ctx context.Context, q db.Querier, actor reqctx.Actor) ([]lifecycle.GateType, error)
}

// Mapper is *rebind.Planner.
type Mapper interface {
	Propose(ctx context.Context, q db.Querier, actor reqctx.Actor, from, to uuid.UUID) ([]rebind.Pair, error)
}

// DraftPatcher is *draft.Service.
type DraftPatcher interface {
	Patch(ctx context.Context, tx db.Tx, in draft.PatchInput) (draft.Result, error)
}

// Publisher is *publish.Service.
type Publisher interface {
	Publish(ctx context.Context, tx db.Tx, in publish.PublishInput) (publish.PublishResult, error)
	PatchDirect(ctx context.Context, tx db.Tx, in publish.DirectInput) (publish.PublishResult, error)
	Restore(ctx context.Context, tx db.Tx, in publish.RestoreInput) (config.Draft, error)
	ListVersions(ctx context.Context, q db.Querier, actor reqctx.Actor, wf uuid.UUID, first, before int) (publish.VersionPage, error)
}

// Entitlements is entitlements.Service.Has: the draft_publish plan check that picks the patch path (RULE-57).
type Entitlements interface {
	Has(ctx context.Context, ws uuid.UUID, key string) bool
}
