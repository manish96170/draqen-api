package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// CompletePreview pages the unfinished issues of one cycle under the viewer predicate (RULE-30) and names the target a rollover would use. It is read
// only and needs nothing from the issues module. first is 0 when omitted: the default is min(DefaultPreviewSize, workspace cap); above the cap it is
// ErrPageTooLarge (400 first out_of_range). The domain reads come before the permission check (lock order step 5 before step 6).
func (s *Cycles) CompletePreview(ctx context.Context, q db.Querier, id uuid.UUID, first int, after string) (Preview, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return Preview{}, err
	}
	if s.comps == nil {
		return Preview{}, ErrNoMover
	}
	c, err := s.store.Get(ctx, q, a.WorkspaceID, id)
	if err != nil {
		return Preview{}, err
	}
	if err := s.visible(ctx, q, a, c.TeamID); err != nil {
		return Preview{}, err
	}
	capN := s.capFor(ctx, q, a.WorkspaceID)
	if first == 0 {
		first = min(DefaultPreviewSize, capN)
	}
	if first < 1 || first > capN {
		return Preview{}, ErrPageTooLarge
	}
	pg, err := s.comps.PreviewPage(ctx, q, s.vis, a, c, first, after)
	if err != nil {
		return Preview{}, err
	}
	tg, err := s.comps.NextTarget(ctx, q, a.WorkspaceID, c)
	if err != nil {
		return Preview{}, err
	}
	var create bool
	var perr error
	if tg == nil {
		var pol TeamPolicy
		pol, perr = s.policy.Team(ctx, q, a.WorkspaceID, c.TeamID)
		create = pol.Enabled
	}
	if err := s.gate.Require(ctx, a, atomCycleComplete, authz.Scope{TeamID: c.TeamID}, true); err != nil {
		return Preview{}, err
	}
	if perr != nil {
		return Preview{}, perr
	}
	return Preview{CycleID: c.ID, PreviewPage: pg, Target: tg, WillCreate: create, Default: ActionRollover}, nil
}
