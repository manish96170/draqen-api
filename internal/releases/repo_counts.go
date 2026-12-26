package releases

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

type countFrag struct {
	where   sqlb.Fragment
	version uuid.UUID
}

func (f countFrag) Write(b *sqlb.Builder) string {
	return countHead + f.where.Write(b) + " AND iv.workspace_id = i.workspace_id AND iv.version_id = " + b.Arg(f.version) + " AND iv.kind = 'fix'"
}

// LiveCounts counts the fix links of a version the viewer may see. The stored counters hold every issue, so they are used only when no
// restricted issue exists and the viewer is internal (RULE-30); this is the other path.
func (PgStore) LiveCounts(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, version uuid.UUID) (Counters, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.Count})
	if err != nil || comp.DenyAll() {
		return Counters{}, err
	}
	sql, args := sqlb.Bind(countFrag{where: comp.Predicate(), version: version}, 1)
	var c Counters
	err = q.QueryRow(ctx, sql, args...).Scan(&c.Issues, &c.Fixed, &c.Done, &c.Unresolved)
	return c, err
}

// TeamVisible reports whether team is visible to user: a private team only to its members.
func (PgStore) TeamVisible(ctx context.Context, q db.Querier, ws, user, team uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, sqlTeamVisible, ws, user, team).Scan(&ok)
	return ok, err
}
