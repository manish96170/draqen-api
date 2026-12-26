package publish

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// SLAApplier is the write-through of the SLA pause toggle to module 05 (RULE-7, F06 8.4 step 3); F06-16 implements it over sla.SetStatusPause and
// the pause rules. ApplyPause runs inside the publish transaction: an error rolls the whole publish back, so a failed write-through leaves the
// workflow rows, the version and the SLA rows as they were. Paused reads the current toggles for Snapshot.
type SLAApplier interface {
	Paused(ctx context.Context, q db.Querier, ws uuid.UUID, statusIDs []uuid.UUID) (map[uuid.UUID]bool, error)
	ApplyPause(ctx context.Context, tx db.Tx, c PauseChange, source string) error
}

// UnavailableSLA is the default while F06-16 is not wired: nothing is paused, and a publish that changes a toggle fails closed.
type UnavailableSLA struct{}

func (UnavailableSLA) Paused(context.Context, db.Querier, uuid.UUID, []uuid.UUID) (map[uuid.UUID]bool, error) {
	return map[uuid.UUID]bool{}, nil
}

func (UnavailableSLA) ApplyPause(context.Context, db.Tx, PauseChange, string) error {
	return unavailable(ErrSLAUnavailable)
}

// LiveInfo is what Store.Live says about the workflow row itself.
type LiveInfo struct{ Found, Archived bool }

// StatusState is a status row seen by id: the workflow it belongs to, whether it is soft-deleted and whether a deletion plan (any status but
// cancelled) names it. Such a row is never revived (RULE-58).
type StatusState struct {
	Workflow uuid.UUID
	Deleted  bool
	Planned  bool
}

// Reader reads the live workflow tables; every method takes the querier of the transaction.
type Reader interface {
	Live(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (draft.Doc, LiveInfo, error)
	StatusStates(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]StatusState, error)
}

// Writer applies a Plan to the rows in the publish transaction. Lock takes the workflow and status rows (lock-order step 2) and must run before
// the live state is read for the plan; Write returns the new published_version.
type Writer interface {
	Lock(ctx context.Context, tx db.Tx, ws, wf uuid.UUID) error
	Write(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) (int, error)
}

// FactReader reads what validate.Run needs outside the documents (RULE-12, 31, 32, 11). A read error is an error of the validation, never an
// empty answer.
type FactReader interface {
	Teams(ctx context.Context, q db.Querier, ws, wf uuid.UUID) ([]uuid.UUID, error)
	IssueCounts(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error)
	References(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]int, error)
	RolesExist(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error)
	GroupsExist(ctx context.Context, q db.Querier, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error)
}

// VersionReader reads config_versions and the drafts of a workflow.
type VersionReader interface {
	Versions(ctx context.Context, q db.Querier, ws, wf uuid.UUID, first, before int) (VersionPage, error)
	Version(ctx context.Context, q db.Querier, ws, wf uuid.UUID, number int) (VersionRow, bool, error)
	Exists(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (bool, error)
	LatestDraft(ctx context.Context, q db.Querier, ws, wf uuid.UUID) (DraftRef, bool, error)
	// LockLatestDraft takes the epoch row, then the newest draft row FOR UPDATE (lock-order step 1), so an expected_draft_version check cannot race a save.
	LockLatestDraft(ctx context.Context, tx db.Tx, ws, wf uuid.UUID) (DraftRef, bool, error)
}

// Store is the whole repository (PgStore).
type Store interface {
	Reader
	Writer
	FactReader
	VersionReader
}

// Modes answers workflow.transition_mode of a team: "strict" or "free" (engine.SettingsMode implements it).
type Modes interface {
	TransitionMode(ctx context.Context, q db.Querier, ws, team uuid.UUID) (string, error)
}

// Recompute enqueues the category recompute job of RULE-4 in the publish transaction; an error fails the publish.
type Recompute interface {
	EnqueueRecompute(ctx context.Context, tx db.Tx, workflow uuid.UUID, statusIDs []uuid.UUID) error
}

// Engine is the subset of config.Engine the service uses (config.Service implements it).
type Engine interface {
	Publish(ctx context.Context, tx db.Tx, id uuid.UUID, comment string, by uuid.UUID) (config.Version, error)
	DirectPublish(ctx context.Context, tx db.Tx, s config.Subject, doc json.RawMessage, by uuid.UUID) (config.Version, error)
	Restore(ctx context.Context, tx db.Tx, s config.Subject, version int, by uuid.UUID) (config.Draft, error)
}
