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

func (PgStore) RequestsPage(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws uuid.UUID, f RequestFilter, limit int) ([]RequestRow, error) {
	var comp visibility.Composed
	var seeIssues bool
	if f.IssueID != uuid.Nil || f.Unlinked {
		var err error
		comp, err = vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.List})
		if seeIssues, err = linkVisible(comp, err); err != nil {
			return nil, err
		}
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		where := "r.workspace_id = " + b.Arg(ws) + " AND r.deleted_at IS NULL"
		if f.Customer != uuid.Nil {
			where += " AND r.customer_id = " + b.Arg(f.Customer)
		}
		if f.Allowed != nil {
			where += " AND r.customer_id = ANY(" + b.Arg(f.Allowed) + "::uuid[])"
		}
		if f.State != "" {
			where += " AND r.state = " + b.Arg(f.State)
		}
		if f.Src != "" {
			where += " AND r.source = " + b.Arg(f.Src)
		}
		if f.Q != "" {
			where += " AND r.search @@ plainto_tsquery('simple', " + b.Arg(f.Q) + ")"
		}
		const link = "SELECT 1 FROM customer_request_issues x JOIN issues i ON (i.workspace_id, i.id) = (x.workspace_id, x.issue_id) WHERE x.workspace_id = r.workspace_id AND x.request_id = r.id AND "
		if f.IssueID != uuid.Nil {
			if !seeIssues {
				where += " AND FALSE"
			} else {
				where += " AND EXISTS (" + link + "x.issue_id = " + b.Arg(f.IssueID) + " AND " + comp.Where.Write(b) + ")"
			}
		}
		if f.Unlinked && seeIssues {
			where += " AND NOT EXISTS (" + link + comp.Where.Write(b) + ")"
		}
		if f.AfterAt != nil {
			where += " AND (r.created_at, r.id) < (" + b.Arg(f.AfterAt.At) + ", " + b.Arg(f.AfterAt.ID) + ")"
		}
		return "SELECT " + reqCols + " FROM customer_requests r WHERE " + where + " ORDER BY r.created_at DESC, r.id DESC LIMIT " + strconv.Itoa(limit)
	}), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RequestRow
	for rows.Next() {
		r, err := scanReq(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LinkedIssues reads the linked issues the actor may see through the composed issue.read predicate (none without the L1b provider).
func (PgStore) LinkedIssues(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, ws uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]LinkedIssue, error) {
	out := map[uuid.UUID][]LinkedIssue{}
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.List})
	if errors.Is(err, visibility.ErrLayerMissing) || err == nil && (comp.DenyAll || len(ids) == 0) {
		return out, nil // fail closed (lane A: no L1b provider)
	}
	if err != nil {
		return nil, err
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return `SELECT x.request_id, i.id, t.key || '-' || i.number, i.title, i.status_category FROM customer_request_issues x
JOIN issues i ON (i.workspace_id, i.id) = (x.workspace_id, x.issue_id) JOIN teams t ON (t.workspace_id, t.id) = (i.workspace_id, i.team_id)
WHERE x.workspace_id = ` + b.Arg(ws) + ` AND x.request_id = ANY(` + b.Arg(ids) + `::uuid[]) AND ` + comp.Where.Write(b) + ` ORDER BY x.request_id, i.number`
	}), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rid uuid.UUID
		var li LinkedIssue
		if err = rows.Scan(&rid, &li.ID, &li.Identifier, &li.Title, &li.StatusCategory); err != nil {
			return nil, err
		}
		out[rid] = append(out[rid], li)
	}
	return out, rows.Err()
}

// linkVisible decides what a Compose result means for a link filter: an issue.read predicate to apply, or (no L1b provider, a deny-all plan) no visible link at all:
// issue_id then matches nothing and every request counts as unlinked (fail closed, never a wider predicate).
func linkVisible(comp visibility.Composed, err error) (bool, error) {
	if err != nil && !errors.Is(err, visibility.ErrLayerMissing) {
		return false, err
	}
	return err == nil && !comp.DenyAll, nil
}
