package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const atomCapacityEdit = "cycle.capacity.edit"

// CapacityStatus returns the capacity rows of a cycle with planned load and over-capacity flag (RULE-17). The reads (cycle, team policy, working days,
// rows and load under the viewer predicate of the actor, RULE-30) come before the one permission check; a cycle of a team the caller cannot see is 404.
func (s *Cycles) CapacityStatus(ctx context.Context, q db.Querier, id uuid.UUID) (CapacityList, error) {
	a, err := actorOf(ctx)
	if err != nil {
		return CapacityList{}, err
	}
	if !s.capacityWired() {
		return CapacityList{}, ErrNoCapacity
	}
	c, err := s.store.Get(ctx, q, a.WorkspaceID, id)
	if err != nil {
		return CapacityList{}, err
	}
	verr := s.visible(ctx, q, a, c.TeamID)
	list, lerr := s.capacityList(ctx, q, a, c)
	if err := s.gate.Require(ctx, a, atomCycleRead, authz.Scope{TeamID: c.TeamID}, true); err != nil {
		return CapacityList{}, err
	}
	if verr != nil {
		return CapacityList{}, verr
	}
	return list, lerr
}

// capacityList reads the report and applies RULE-17 with the working days of the workspace calendar over the cycle span in the team time zone.
func (s *Cycles) capacityList(ctx context.Context, q db.Querier, a reqctx.Actor, c Cycle) (CapacityList, error) {
	pol, err := s.policy.Team(ctx, q, a.WorkspaceID, c.TeamID)
	if err != nil {
		return CapacityList{}, err
	}
	days, err := s.capStore.WorkingDays(ctx, q, a.WorkspaceID)
	if err != nil {
		return CapacityList{}, err
	}
	rep, err := s.capStore.Report(ctx, q, s.vis, a, c)
	if err != nil {
		return CapacityList{}, err
	}
	return listOf(c, rep, workingDaysIn(pol.Location, c.StartsAt, c.EndsAt, days)), nil
}
