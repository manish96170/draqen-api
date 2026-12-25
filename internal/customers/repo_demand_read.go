package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// IssueVisibleRead reads the id of one issue (uuid, or TEAM-number) through the composed issue.read predicate.
func (PgStore) IssueVisibleRead(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws uuid.UUID, ref string) (uuid.UUID, bool, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.Get})
	if errors.Is(err, visibility.ErrLayerMissing) || err == nil && comp.DenyAll() {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		where := comp.Predicate().Write(b) // the composed predicate first: it numbers its own placeholders
		var by string
		if id, perr := uuid.Parse(ref); perr == nil {
			by = "i.id = " + b.Arg(id) + "::uuid"
		} else {
			by = "(t.key || '-' || i.number::text) = " + b.Arg(ref) + "::text"
		}
		return "SELECT i.id FROM issues i JOIN teams t ON (t.workspace_id, t.id) = (i.workspace_id, i.team_id) WHERE " + where + " AND " + by
	}), 1)
	ids, err := uuidsOf(ctx, q, stmt, args...)
	if err != nil || len(ids) != 1 {
		return uuid.Nil, false, err
	}
	return ids[0], true, nil
}

// DemandCustomers is the customer list of an issue's demand (distinct customers of live requests).
func (PgStore) DemandCustomers(ctx context.Context, q db.Querier, ws, issue uuid.UUID) ([]DemandCustomerRow, error) {
	rows, err := q.Query(ctx, sqlDemandCustomers, ws, issue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DemandCustomerRow
	for rows.Next() {
		var c DemandCustomerRow
		if err = rows.Scan(&c.ID, &c.Name, &c.TierKey, &c.Requests, &c.ARRBase); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
