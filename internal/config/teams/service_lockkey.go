package teams

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// LockKey sets key_locked_at of the team once, in the issue-create transaction of the caller (RULE-7, Teams.LockKey of F03 section 2.2).
//
// Trusted-caller contract: the caller (module issues) has already checked issue.create on the team and full visibility of a private team for the same
// actor, workspace and team in this very transaction, and calls LockKey after taking team_counters (DEC-2 step 3). LockKey re-checks what it can and fails
// closed: no actor, a workspace that differs from the actor's or from the transaction's, a transaction that is not the one of ctx or cannot write
// (ErrTenantMismatch), a team that is unknown or that the actor may not see (ErrNotFound, no difference between them), an actor without issue.create
// on the team (ErrNoAuthority). A rollback of the transaction leaves key_locked_at unset. A second call is a no-op.
//
// Locks: one UPDATE of teams, which locks the row FOR NO KEY UPDATE (key_locked_at is not an indexed column); it waits for a key change in flight, which
// holds FOR UPDATE until its commit, and it never blocks a foreign key insert (FOR KEY SHARE). It takes no team_counters lock itself.
func (s *Service) LockKey(ctx context.Context, tx pgx.Tx, ws, team uuid.UUID) error {
	q := db.QuerierOfTx(tx)
	a, err := tenant(ctx, q, true)
	if err != nil {
		return err
	}
	if ws != a.WorkspaceID || team == uuid.Nil {
		return ErrTenantMismatch
	}
	t, err := s.store.Get(ctx, q, ws, team, LockNone)
	if err != nil {
		return err
	}
	if ok, err := s.visible(ctx, q, a, t); err != nil || !ok {
		return orNotFound(err)
	}
	if d, err := s.gate.Can(ctx, a, atomIssueCreate, authz.Scope{TeamID: team}); err != nil || !d.Allow {
		return orNoAuthority(err)
	}
	live, _, err := s.store.SetKeyLocked(ctx, q, ws, team)
	if err != nil {
		return err
	}
	if !live {
		return ErrNotFound
	}
	return nil
}

func orNoAuthority(err error) error {
	if err != nil {
		return err
	}
	return ErrNoAuthority
}
