package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Delete soft-deletes a cycle that never started and holds no issues (RULE-5), under the row lock, and stages cycle.deleted.
func (s *Cycles) Delete(ctx context.Context, tx db.Tx, id uuid.UUID) error {
	a, err := actorOf(ctx)
	if err != nil {
		return err
	}
	cur, err := s.store.Lock(ctx, tx, a.WorkspaceID, id)
	if err != nil {
		return err
	}
	verr := s.visible(ctx, tx, a, cur.TeamID)
	if err := s.gate.Require(ctx, a, atomCycleManage, authz.Scope{TeamID: cur.TeamID}, true); err != nil {
		return err
	}
	if verr != nil {
		return verr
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
