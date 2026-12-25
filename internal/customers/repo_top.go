package customers

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// topOrder: customers is served by ix_issue_support_demand only when the team is pinned (its key is (workspace, team, count, issue)); revenue by
// ix_issue_support_demand_rev; requests has NO index (it sorts the demand_request_count > 0 set). EXPLAIN tests pin the first two and document the gap.
func topOrder(by string) (cond, order string) {
	switch by {
	case "revenue":
		return "s.demand_request_count > 0", "s.demand_revenue_cents DESC, s.issue_id DESC"
	case "requests":
		return "s.demand_request_count > 0", "s.demand_request_count DESC, s.issue_id DESC"
	}
	return "s.demand_customer_count > 0", "s.demand_customer_count DESC, s.issue_id DESC"
}

// TopRequested ranks issues by demand behind the central issue.read predicate, applied BEFORE the LIMIT. Without the L1b provider the composer fails
// closed and the list is empty.
func (PgStore) TopRequested(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws uuid.UUID, in TopQuery, limit int) ([]TopRow, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.List})
	if errors.Is(err, visibility.ErrLayerMissing) || err == nil && comp.DenyAll() {
		return nil, nil // fail closed (lane A: no L1b provider)
	}
	if err != nil {
		return nil, err
	}
	cond, order := topOrder(in.By)
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return `SELECT i.id, i.team_id, t.key, i.number, i.title, i.status_category, s.demand_customer_count, s.demand_request_count, s.demand_revenue_cents
FROM issue_support s JOIN issues i ON (i.workspace_id, i.id) = (s.workspace_id, s.issue_id) JOIN teams t ON (t.workspace_id, t.id) = (i.workspace_id, i.team_id)
WHERE s.workspace_id = ` + b.Arg(ws) + ` AND ` + cond + ` AND ` + comp.Predicate().Write(b) +
			pins(b, in) +
			` ORDER BY ` + order + ` LIMIT ` + strconv.Itoa(limit)
	}), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopRow
	for rows.Next() {
		var r TopRow
		if err = rows.Scan(&r.ID, &r.TeamID, &r.Team, &r.Number, &r.Title, &r.StatusCategory, &r.Demand.Customers, &r.Demand.Requests, &r.Demand.Revenue); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// pins are the optional team and project filters, written only when set. The team is pinned on BOTH tables: s.team_id lets ix_issue_support_demand serve
// the ordering (its key is (workspace, team, count, issue)); i.team_id stays the authoritative filter.
func pins(b *sqlb.Builder, in TopQuery) (out string) {
	if in.TeamID != uuid.Nil {
		out += " AND s.team_id = " + b.Arg(in.TeamID) + " AND i.team_id = " + b.Arg(in.TeamID)
	}
	if in.Project != uuid.Nil {
		out += " AND i.project_id = " + b.Arg(in.Project)
	}
	return out
}
