package groups

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/authzinv"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// LockMode is the row lock a read of a group takes.
type LockMode int

const (
	LockNone   LockMode = iota
	LockShare           // FOR SHARE: a member write (they run side by side; archive and edits wait for them)
	LockUpdate          // FOR UPDATE: an edit or the archive
)

// Store is the table access of the groups service. Every call runs on the querier of a tenant transaction the caller opened, so RLS isolates the
// workspace; ws is still named in every statement.
type Store interface {
	// Get reads a group (archived ones too) with its live member count; ErrNotFound when absent in the workspace.
	Get(ctx context.Context, q db.Querier, ws, id uuid.UUID, mode LockMode) (Group, error)
	// List reads at most limit rows after the cursor in the order of lower(name), id.
	List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery, limit int) ([]Group, error)
	// Insert maps a name collision to ErrNameTaken.
	Insert(ctx context.Context, q db.Querier, g Group) error
	// Update writes name and description of the row at version and bumps the version; false when the row is not at that version.
	Update(ctx context.Context, q db.Querier, ws, id uuid.UUID, version int, name string, desc *string) (bool, error)
	// Archive sets archived_at and bumps the version of a live group; false when it was archived already.
	Archive(ctx context.Context, q db.Querier, ws, id uuid.UUID) (bool, error)
	// LiveAssignments counts the live role assignments the group holds.
	LiveAssignments(ctx context.Context, q db.Querier, ws, group uuid.UUID) (int, error)
	// RevokeAssignments revokes the live role assignments of the group and returns their ids.
	RevokeAssignments(ctx context.Context, q db.Querier, ws, group uuid.UUID, by *uuid.UUID) ([]uuid.UUID, error)
	// DeleteMembers removes every membership of the group and returns the user ids.
	DeleteMembers(ctx context.Context, q db.Querier, ws, group uuid.UUID) ([]uuid.UUID, error)
	// MemberStates reads the workspace membership of the users under a share lock, in user id order; unknown users are absent.
	MemberStates(ctx context.Context, q db.Querier, ws uuid.UUID, users []uuid.UUID) ([]MemberState, error)
	// AddMembers inserts the users that are not in the group yet and returns exactly those ids.
	AddMembers(ctx context.Context, q db.Querier, ws, group uuid.UUID, memberType string, users []uuid.UUID) ([]uuid.UUID, error)
	// RemoveMember deletes one membership; false when the user was not in the group.
	RemoveMember(ctx context.Context, q db.Querier, ws, group, user uuid.UUID) (bool, error)
	// ListMembers reads at most limit memberships after the user id, ordered by user id.
	ListMembers(ctx context.Context, q db.Querier, ws, group uuid.UUID, after *uuid.UUID, limit int) ([]Member, error)
}

// GrantChecker is the escalation check of RULE-14 applied to a group join: adding a user to a group that holds role assignments gives the user those
// roles at once, so the actor's own power must cover EVERY live assignment of the group (role, scope, owner-role protection, and the case that the actor
// adds itself). It returns ErrEscalationForbidden when it does not. The checker belongs to F02-13 (assign.CanGrant); until it is wired the default
// DenyGrants refuses (fail closed), so only groups without live assignments accept members.
type GrantChecker interface {
	CheckGroupGrants(ctx context.Context, q db.Querier, actor reqctx.Actor, ws, group uuid.UUID, users []uuid.UUID) error
}

// DenyGrants is the fail-closed default GrantChecker.
type DenyGrants struct{}

func (DenyGrants) CheckGroupGrants(context.Context, db.Querier, reqctx.Actor, uuid.UUID, uuid.UUID, []uuid.UUID) error {
	return ErrEscalationForbidden
}

// Events stages group.* and role_assignment.* events on the unit of the transaction.
type Events interface {
	Emit(ctx context.Context, tx db.Tx, ev events.Event) error
}

// Invalidator is the F02-04 per-transaction authorization invalidation. Begin registers the commit hook before any event is staged; Mark records what the
// mutation touched. The default is authzinv.
type Invalidator interface {
	Begin(ctx context.Context, tx db.Tx) error
	Mark(ctx context.Context, tx db.Tx, m authzinv.Mark) error
}

// AuthzInv is the production Invalidator.
type AuthzInv struct{}

func (AuthzInv) Begin(ctx context.Context, tx db.Tx) error { return authzinv.Begin(ctx, tx) }

func (AuthzInv) Mark(ctx context.Context, tx db.Tx, m authzinv.Mark) error {
	return authzinv.MarkDirty(ctx, tx, m)
}

// UnitEvents stages events on the Unit of the transaction (events.From); the pre-commit hook of the transaction seals it.
type UnitEvents struct{}

func (UnitEvents) Emit(ctx context.Context, tx db.Tx, ev events.Event) error {
	return events.From(tx).Emit(ctx, ev)
}
