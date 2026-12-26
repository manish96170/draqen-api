package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

type countFrag struct {
	head  string
	where sqlb.Fragment
	cycle uuid.UUID
}

func (f countFrag) Write(b *sqlb.Builder) string {
	return f.head + f.where.Write(b) + " AND i.cycle_id = " + b.Arg(f.cycle)
}

func countHeadOf(u CapacityUnit) string {
	switch u {
	case UnitHours:
		return countHeadHours
	case UnitIssues:
		return countHeadIssues
	}
	return countHeadPoints
}

// LiveCounts counts the issues of a cycle the viewer may see. The stored counters hold every issue, so they are used only when no restricted
// issue exists and the viewer is internal (RULE-30); this is the other path. The stored added, removed and capacity counters carry over.
func (PgStore) LiveCounts(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, c Cycle) (Counters, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.Count})
	if err != nil {
		return Counters{}, err
	}
	out := c.Counters
	out.Scope, out.Started, out.Completed, out.Canceled, out.ScopeEstimate, out.CompletedEstimate = 0, 0, 0, 0, 0, 0
	if comp.DenyAll() {
		return out, nil
	}
	sql, args := sqlb.Bind(countFrag{head: countHeadOf(c.CapacityUnit), where: comp.Predicate(), cycle: c.ID}, 1)
	n := &out
	err = q.QueryRow(ctx, sql, args...).Scan(&n.Scope, &n.Started, &n.Completed, &n.Canceled, &n.ScopeEstimate, &n.CompletedEstimate)
	return out, err
}
