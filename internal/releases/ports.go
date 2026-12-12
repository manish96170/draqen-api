package releases

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// Service is the public interface of this module for versions (F11 2.2). Callers open the tenant transaction (db.WithTx or db.Read with the
// actor in ctx) and pass it; the workspace is the actor's. The release artefact (F11-14), notes (F11-15) and move unresolved (F11-13) are added
// by their units.
type Service interface {
	Get(ctx context.Context, q db.Querier, id uuid.UUID) (Version, error)
	List(ctx context.Context, q db.Querier, in ListQuery) (Page[Version], error)
	Create(ctx context.Context, tx db.Tx, in CreateInput) (Result, error)
	// Update applies the patch under the row lock; a state change follows the RULE-24 machine.
	Update(ctx context.Context, tx db.Tx, id uuid.UUID, in UpdateInput) (Result, error)
	// Delete soft-deletes the version and removes its issue_versions rows (RULE-27).
	Delete(ctx context.Context, tx db.Tx, id uuid.UUID) error
	ListIssues(ctx context.Context, q db.Querier, in IssuesQuery) (Page[IssueRow], error)
	// CheckIssueScope returns ErrScopeMismatch when one of the versions does not contain the issue (RULE-23), ErrNotFound when one is unknown.
	// The issue service calls it before it writes issue_versions.
	CheckIssueScope(ctx context.Context, q db.Querier, issueID uuid.UUID, versionIDs []uuid.UUID) error
}

// Store is the versions and issue_versions table access. Every call runs on the querier of a tenant transaction the caller opened, so RLS
// isolates the workspace; ws is still named in every statement.
type Store interface {
	Get(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Version, error)
	// Lock reads the version with FOR UPDATE; it serialises state changes, edits and delete on one version.
	Lock(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Version, error)
	List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery) (Page[Version], error)
	Insert(ctx context.Context, q db.Querier, in NewVersion) (Version, error)
	// Update applies c when the stored version equals expected, bumps version and returns the row (ErrVersionConflict otherwise).
	Update(ctx context.Context, q db.Querier, ws, id uuid.UUID, expected int, c Change) (Version, error)
	// SoftDelete removes the issue_versions rows and sets deleted_at; ErrReleasePublished while a published release exists.
	SoftDelete(ctx context.Context, q db.Querier, ws, id uuid.UUID) error
	// SortKeyBefore returns a key that sorts just before the version before (nil: after every live version).
	SortKeyBefore(ctx context.Context, q db.Querier, ws uuid.UUID, before *uuid.UUID) (string, error)
	// ScopeMismatches counts, among versionIDs, the live versions whose scope does not contain the issue, and how many ids exist.
	ScopeMismatches(ctx context.Context, q db.Querier, ws, issueID uuid.UUID, versionIDs []uuid.UUID) (mismatched, found int, err error)
	// ListIssues pages the issues of one version under the viewer predicate of the actor (RULE-30).
	ListIssues(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in IssuesQuery) (Page[IssueRow], error)
	// LiveCounts counts the fix links of a version under the viewer predicate of the actor (RULE-30).
	LiveCounts(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, version uuid.UUID) (Counters, error)
	// TeamVisible reports whether the team is visible to the user (a private team only to its members).
	TeamVisible(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (bool, error)
}

// Events stages the release.* events on the unit of tx. The sync id is allocated by the pre-commit hook of the transaction (the last
// allocation, lock order step 8); a caller reads it with SyncOf after the transaction committed.
type Events interface {
	Emit(ctx context.Context, tx db.Tx, ev events.Event) error
	// AuditOnly writes the audit row of an action whose event cannot be staged (no ordering scope, see Versions.stage).
	AuditOnly(ctx context.Context, tx db.Tx, a events.AuditRow) error
}

// Result is a written version.
type Result struct{ Version Version }

// CreateInput is a create request; the service normalises and validates it (RULE-22).
type CreateInput struct {
	ScopeType              ScopeType
	TeamID, ProjectID      *uuid.UUID
	Name                   string
	Description            *string
	StartDate, ReleaseDate *string
}

// UpdateInput is a patch; unset fields stay. Dates are YYYY-MM-DD.
type UpdateInput struct {
	Expected               *int
	Name                   *string
	Description            Opt[string]
	StartDate, ReleaseDate Opt[string]
	State                  *State
	MoveUnresolvedTo       Opt[uuid.UUID]
	SortBefore             Opt[uuid.UUID]
}
