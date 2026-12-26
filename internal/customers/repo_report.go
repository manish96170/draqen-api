package customers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// groupExpr is the key and label of each group_by. The label of an owner is the user name, of a tier the tier name; status and band are their own label.
var groupExpr = map[string][3]string{
	"tier":        {"c.tier_id::text", "t.name", "LEFT JOIN customer_tiers t ON t.workspace_id = c.workspace_id AND t.id = c.tier_id"},
	"owner":       {"c.owner_id::text", "u.name", "LEFT JOIN users u ON u.id = c.owner_id"},
	"status":      {"c.status", "c.status", ""},
	"health_band": {"c.health_band", "c.health_band", ""},
}

// Groups counts the customers the composed predicate lets through by one key, with the list's filter, archived switch and RULE-8 (merged-away rows never).
func (PgStore) Groups(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in GroupQuery) ([]Group, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: AtomRead, Entity: "customer", Alias: "c", Mode: visibility.Count})
	if err != nil {
		return nil, err
	}
	if comp.DenyAll() {
		return nil, forbidden()
	}
	g := groupExpr[in.GroupBy]
	spec := ListSpec{Query: ListQuery{IncludeArchived: in.IncludeArchived, Filter: in.Filter}}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		where := append([]string{comp.Predicate().Write(b)}, listFilters(b, spec)...)
		return "SELECT " + g[0] + ", min(" + g[1] + "), count(*) FROM customers c " + g[2] + " WHERE " + strings.Join(where, " AND ") +
			" GROUP BY " + g[0] + " ORDER BY (" + g[0] + ") IS NULL, min(" + g[1] + "), " + g[0]
	}), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var k, label *string
		var n int
		if err = rows.Scan(&k, &label, &n); err != nil {
			return nil, err
		}
		gr := Group{Key: k, Count: n}
		if k != nil && label != nil {
			gr.Label = *label
		}
		out = append(out, gr)
	}
	return out, rows.Err()
}

func (PgStore) Summary(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws, customer uuid.UUID, requests bool) (Summary, error) {
	var s Summary
	err := q.QueryRow(ctx, sqlSummary, ws, customer).Scan(&s.OpenIssueCount, &s.BreachedOpenCount, &s.AtRiskOpenCount, &s.WaitingOnCustomerCount, &s.Closed30d, &s.Opened30d)
	if err != nil {
		return s, err
	}
	var csat *string
	var open int
	err = q.QueryRow(ctx, sqlSummaryReq, ws, customer).Scan(&open, &csat, &s.LastActivityAt, &s.HealthBand)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, NotFound()
	}
	if err != nil {
		return s, err
	}
	if requests {
		s.OpenRequests = &open
		linked, err := linkedIssues(ctx, q, vis, actor, ws, customer)
		if err != nil {
			return s, err
		}
		s.LinkedIssueCount = &linked
	}
	if csat != nil {
		n := json.Number(*csat)
		s.CSATAvg90d = &n
	}
	return s, err
}

func (PgStore) ActivityPos(ctx context.Context, q db.Querier, ws, customer, id uuid.UUID) (ActivityPos, error) {
	p := ActivityPos{ID: id}
	err := q.QueryRow(ctx, sqlActivityPos, ws, customer, id).Scan(&p.At)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, CursorStale()
	}
	return p, err
}

func (PgStore) ActivityPage(ctx context.Context, q db.Querier, ws, customer uuid.UUID, after *ActivityPos, limit int) ([]ActivityRow, error) {
	var rows pgx.Rows
	var err error
	if after == nil {
		rows, err = q.Query(ctx, sqlActivityFirst, ws, customer, limit)
	} else {
		rows, err = q.Query(ctx, sqlActivityNext, ws, customer, after.At, after.ID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ActivityRow
	for rows.Next() {
		var r ActivityRow
		if err = rows.Scan(&r.ID, &r.EventType, &r.ActorType, &r.ActorID, &r.Payload, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// linkedIssues counts the linked issues through the central issue visibility (F14 6.5), so the number never discloses a restricted issue.
//
// FAIL CLOSED (LANE A GAP): the issue composer needs the L1b security-level layer, which has no provider in the platform yet; Compose then returns
// visibility.ErrLayerMissing. Any fallback predicate would have to re-implement private teams, security levels, project scopes and the other layers, and
// a partial one discloses; so until the platform provider exists the count is 0 for EVERY actor (an understatement, never a disclosure).
func linkedIssues(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws, customer uuid.UUID) (int, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.Count})
	switch {
	case errors.Is(err, visibility.ErrLayerMissing):
		return 0, nil
	case err != nil:
		return 0, err
	case comp.DenyAll():
		return 0, nil
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return sqlLinkedHead + b.Arg(ws) + " AND l.customer_id = " + b.Arg(customer) + ") AND " + comp.Predicate().Write(b)
	}), 1)
	var n int
	return n, q.QueryRow(ctx, stmt, args...).Scan(&n)
}
