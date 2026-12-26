package releases

import (
	"context"
	"strconv"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

const listIssues = "issues"

// scopeFrag is the statement of the scope listing around the composed viewer predicate (F11 8.2): the predicate comes from Compose, the
// caller's own filters are parameters of the same builder, so the placeholders never collide.
type scopeFrag struct {
	where sqlb.Fragment
	in    IssuesQuery
	cur   *cursor
	limit int
}

func (f scopeFrag) Write(b *sqlb.Builder) string {
	s := issueHead + f.where.Write(b) + " AND iv.workspace_id = i.workspace_id AND iv.version_id = " + b.Arg(f.in.VersionID) + " AND iv.kind = " + b.Arg(string(f.in.Kind))
	if f.in.Unresolved != nil {
		if *f.in.Unresolved {
			s += " AND i.status_category NOT IN ('completed', 'canceled')"
		} else {
			s += " AND i.status_category IN ('completed', 'canceled')"
		}
	}
	if f.cur != nil {
		s += " AND (i.sort_key, i.id) > (" + b.Arg(f.cur.K) + "::text, " + b.Arg(f.cur.I) + "::uuid)"
	}
	return s + " ORDER BY i.sort_key, i.id LIMIT " + b.Arg(f.limit)
}

// ListIssues pages the issues of one version, keyset by (issues.sort_key, id), under the viewer predicate of the actor (RULE-30): restricted,
// private-team and customer-hidden issues never appear, whatever the version row says.
func (st PgStore) ListIssues(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in IssuesQuery) (Page[IssueRow], error) {
	n, err := pageSize(in.First)
	if err != nil {
		return Page[IssueRow]{}, err
	}
	if in.Kind != KindFix && in.Kind != KindAffects {
		return Page[IssueRow]{}, ErrBadQuery
	}
	if st.Ring == nil {
		return Page[IssueRow]{}, ErrNoCursorKey
	}
	un := "-"
	if in.Unresolved != nil {
		un = strconv.FormatBool(*in.Unresolved)
	}
	bind := binding(actor.WorkspaceID, listIssues, in.VersionID.String(), string(in.Kind), un, actor.UserID.String())
	cur, err := decodeCursor(st.Ring, listIssues, in.After, bind)
	if err != nil {
		return Page[IssueRow]{}, err
	}
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.List})
	if err != nil {
		return Page[IssueRow]{}, err
	}
	if comp.DenyAll() {
		return Page[IssueRow]{}, nil
	}
	sql, args := sqlb.Bind(scopeFrag{where: comp.Predicate(), in: in, cur: cur, limit: n + 1}, 1)
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return Page[IssueRow]{}, err
	}
	defer rows.Close()
	var page Page[IssueRow]
	for rows.Next() {
		var r IssueRow
		var prio int16
		if err := rows.Scan(&r.ID, &r.Identifier, &r.Title, &r.StatusID, &r.StatusCategory, &r.IssueTypeID, &prio, &r.SortKey, &r.AssigneeIDs); err != nil {
			return Page[IssueRow]{}, err
		}
		r.Priority = int(prio)
		page.Nodes = append(page.Nodes, r)
	}
	if err := rows.Err(); err != nil {
		return Page[IssueRow]{}, err
	}
	if len(page.Nodes) > n {
		page.Nodes, page.HasNext = page.Nodes[:n], true
	}
	if k := len(page.Nodes); k > 0 {
		last := page.Nodes[k-1]
		if page.EndCursor, err = encodeCursor(st.Ring, listIssues, last.SortKey, last.ID, bind); err != nil {
			return Page[IssueRow]{}, err
		}
	}
	return page, nil
}
