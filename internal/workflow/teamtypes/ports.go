package teamtypes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

// Store reads and writes team_issue_types and the team default workflow. Every call runs on the querier of a tenant transaction.
type Store interface {
	// Team reads the live team row; lock takes FOR UPDATE (lock order: team row, then the binding rows). ErrTeamNotFound for a missing team.
	Team(ctx context.Context, q db.Querier, ws, team uuid.UUID, lock bool) (Team, error)
	Rows(ctx context.Context, q db.Querier, ws, team uuid.UUID) ([]Row, error)
	// MissingWorkflows and MissingTypes return the ids of the list that are not a live workflow or a live issue type of the workspace.
	MissingWorkflows(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	MissingTypes(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
	Insert(ctx context.Context, q db.Querier, ws, team uuid.UUID, r Row) error
	Update(ctx context.Context, q db.Querier, ws, team uuid.UUID, r Row) error
	// Touch bumps the team version and sets the default workflow when one is given.
	Touch(ctx context.Context, q db.Querier, ws, team uuid.UUID, defaultWorkflow *uuid.UUID) error
	// RebindActive is true while a workflow.rebind_run job of the (team, type) is queued or running.
	RebindActive(ctx context.Context, q db.Querier, ws, team, typ uuid.UUID) (bool, error)
}

// Rebinds is the part of internal/workflow/rebind the service uses (rebind.PgBatches and rebind.PgEnqueuer, see PgRebinds).
type Rebinds interface {
	Used(ctx context.Context, q db.Querier, ws, team, typ, toWorkflow uuid.UUID) ([]rebind.Used, error)
	Enqueue(ctx context.Context, tx db.Tx, p rebind.Payload) (uuid.UUID, error)
}

// Emitter stages an event in the transaction (events.From(tx).Emit in production).
type Emitter interface {
	Emit(ctx context.Context, tx db.Tx, ev events.Event) error
}

// Bumper bumps config_epochs.workflow_epoch in the transaction and returns the new epoch (config.Bump in production).
type Bumper interface {
	Bump(ctx context.Context, tx db.Tx, ws uuid.UUID) (int64, error)
}

// VisStore reads and writes status_visibility.
type VisStore interface {
	// StatusLive reports whether the status exists and is not deleted.
	StatusLive(ctx context.Context, q db.Querier, ws, status uuid.UUID) (bool, error)
	// TeamLive reports whether the team exists and is not deleted.
	TeamLive(ctx context.Context, q db.Querier, ws, team uuid.UUID) (bool, error)
	Hidden(ctx context.Context, q db.Querier, ws, team, status uuid.UUID) ([]HiddenFor, error)
	// Replace deletes the rows of (team, status) and inserts rows.
	Replace(ctx context.Context, q db.Querier, ws, team, status uuid.UUID, rows []HiddenFor) error
}
