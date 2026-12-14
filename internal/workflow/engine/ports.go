package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Engine is what the issue write path (F04) and the HTTP layer call (F06 2.2). q is the querier of a tenant transaction.
type Engine interface {
	ResolveWorkflow(ctx context.Context, q db.Querier, teamID, issueTypeID uuid.UUID) (WorkflowRef, error)
	InitialStatus(ctx context.Context, q db.Querier, wf WorkflowRef) (Status, error)
	// CheckChange judges one status change or create inside the issue transaction (it locks the target status and stages gate audit rows in tx).
	CheckChange(ctx context.Context, tx db.Tx, in ChangeInput) (*ChangeDecision, error)
	AllowedMoves(ctx context.Context, q db.Querier, in MovesInput) ([]Move, error)
	HiddenStatusIDs(ctx context.Context, q db.Querier, actor reqctx.Actor, teamID uuid.UUID) (map[uuid.UUID]struct{}, error)
}

// AclReader answers the dynamic atom workflow.transition.<from>.<to> (01 authz step 10). true means the edge ACL lets the actor move; no
// edge and no rows is true (open by default). Every implementation must pass acltest.Run.
type AclReader interface {
	TransitionAllowed(ctx context.Context, q db.Querier, actor reqctx.Actor, teamID, workflowID uuid.UUID, from *uuid.UUID, to uuid.UUID) (bool, error)
}

// Repo reads the workflow tables. PgRepo is the implementation; every call runs on the querier of a tenant transaction.
type Repo interface {
	Binding(ctx context.Context, q db.Querier, ws, team, issueType uuid.UUID) (Binding, error)
	Load(ctx context.Context, q db.Querier, ws, workflow uuid.UUID) (*Snapshot, error)
	// LockStatus takes FOR KEY SHARE on the live status row; found is false for a missing or soft-deleted status.
	LockStatus(ctx context.Context, q db.Querier, ws, status uuid.UUID) (workflow uuid.UUID, found bool, err error)
	Visibility(ctx context.Context, q db.Querier, ws, team uuid.UUID) ([]HiddenRow, error)
}

// Epochs reads config_epochs.workflow_epoch (0 when the workspace has no row).
type Epochs interface {
	Workflow(ctx context.Context, q db.Querier, ws uuid.UUID) (int64, error)
}

// ModeSource answers workflow.transition_mode of a team: "strict" or "free".
type ModeSource interface {
	TransitionMode(ctx context.Context, q db.Querier, ws, team uuid.UUID) (string, error)
}

// HoldingsReader reads what a user holds in a team: member type, roles (workspace and team scope) and groups.
type HoldingsReader interface {
	Holdings(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (Holdings, error)
}
