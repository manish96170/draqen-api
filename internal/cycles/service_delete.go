package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// authorizeManage hides a cycle of a team the caller cannot see and asks cycle.manage for the rest (hidden equals absent for a caller without the atom).
func (s *Cycles) authorizeManage(ctx context.Context, q db.Querier, a reqctx.Actor, team uuid.UUID) error {
	if err := s.visible(ctx, q, a, team); err != nil {
		return err
	}
	return s.requireManage(ctx, a, team, true)
}

// denyFirst returns the gate's denial when the caller lacks cycle.manage, else err: a read problem (an invisible team, an unavailable policy) is never
// shown to a caller who may not manage the team, so a denied caller learns nothing beyond the denial.
func (s *Cycles) denyFirst(ctx context.Context, a reqctx.Actor, team uuid.UUID, hide bool, err error) error {
	if derr := s.requireManage(ctx, a, team, hide); derr != nil {
		return derr
	}
	return err
}

// Delete soft-deletes a cycle that never started and holds no issues (RULE-5), under the row lock, and stages cycle.deleted.
func (s *Cycles) Delete(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	a, err := actorOf(ctx)
	if err != nil {
		return err
	}
	pre, err := s.store.Get(ctx, tx, a.WorkspaceID, id)
	if err != nil {
		return err
	}
	cur, err := s.store.Lock(ctx, tx, a.WorkspaceID, id)
	if err != nil {
		return err
	}
	if err := s.authorizeManage(ctx, tx, a, pre.TeamID); err != nil {
		return err
	}
	if !Deletable(clock.From(ctx).Now(), cur) {
		return ErrStarted
	}
	n, err := s.store.IssueCount(ctx, tx, a.WorkspaceID, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrHasIssues
	}
	if err := s.store.SoftDelete(ctx, tx, a.WorkspaceID, id); err != nil {
		return err
	}
	cur.Version++
	return s.stage(ctx, tx, evDeleted(cur))
}
