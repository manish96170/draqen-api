package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type moveKey struct {
	action Action
	to     uuid.UUID
}

type moved struct {
	items                 []CompletionItem
	failed                []MoveFailure
	rolled, backlog, kept int
}

// rollover applies the plan with the mover: one BatchSetCycle per (action, target) group, all on tx, so a failure of the mover rolls back the whole
// completion. keep moves nothing. Issues the mover reports as failed are returned and are not recorded as items.
func (s *Cycles) rollover(ctx context.Context, tx db.Tx, ws, from uuid.UUID, items []CompletionItem) (moved, error) {
	groups, order := map[moveKey][]CompletionItem{}, []moveKey{}
	for _, it := range items {
		k := moveKey{it.Action, it.To}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], it)
	}
	var out moved
	change := newID()
	for _, k := range order {
		g := groups[k]
		if k.action == ActionKeep {
			out.kept += len(g)
			out.items = append(out.items, g...)
			continue
		}
		ids := make([]uuid.UUID, len(g))
		for i, it := range g {
			ids[i] = it.IssueID
		}
		var to *uuid.UUID
		if k.to != uuid.Nil {
			to = &k.to
		}
		res, err := s.mover.BatchSetCycle(ctx, tx, ws, ids, from, to, ReasonRollover, change)
		if err != nil {
			return moved{}, err
		}
		out.failed = append(out.failed, res.Failed...)
		bad := map[uuid.UUID]bool{}
		for _, f := range res.Failed {
			bad[f.IssueID] = true
		}
		for _, it := range g {
			if !bad[it.IssueID] {
				out.items = append(out.items, it)
			}
		}
		if k.action == ActionRollover {
			out.rolled += len(g) - len(bad)
		} else {
			out.backlog += len(g) - len(bad)
		}
	}
	return out, nil
}

// createTarget inserts the cycle after c (RULE-9: no next cycle exists): it starts at the cooldown end of c, lasts as long as c and carries the cooldown
// of the team. The caller holds the team lock.
func (s *Cycles) createTarget(ctx context.Context, tx db.Tx, pol TeamPolicy, c Cycle) (Cycle, error) {
	days := int((c.EndsAt.Sub(c.StartsAt).Hours() + 12) / 24)
	start := c.CooldownEndsAt
	end := AddLocalDays(pol.Location, start, max(days, 1))
	nc := NewCycle{WorkspaceID: c.WorkspaceID, TeamID: c.TeamID, StartsAt: start, EndsAt: end,
		CooldownEndsAt: AddLocalDays(pol.Location, end, pol.CooldownDays), AutoCreated: true, CapacityUnit: c.CapacityUnit}
	return s.insert(ctx, tx, nc)
}
