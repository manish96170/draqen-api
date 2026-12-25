package cycles

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

const previewPurpose = "cycles.preview"

type previewCursor struct {
	K string    `json:"k"`
	I uuid.UUID `json:"i"`
}

func previewBind(ws, cycle uuid.UUID) []byte { return []byte(ws.String() + "|" + cycle.String()) }

func previewHeadOf(u CapacityUnit) string {
	switch u {
	case UnitHours:
		return previewHeadHours
	case UnitIssues:
		return previewHeadIssues
	}
	return previewHeadPoints
}

// previewFrag is the statement of one preview page: the viewer predicate, the cycle, the unfinished filter and the keyset by (sort_key, id).
type previewFrag struct {
	head  string
	where sqlb.Fragment
	cycle uuid.UUID
	after *previewCursor
	limit int
}

func (f previewFrag) Write(b *sqlb.Builder) string {
	s := f.head + f.where.Write(b) + " AND i.cycle_id = " + b.Arg(f.cycle) + unfinishedSQL
	if f.after != nil {
		s += " AND (i.sort_key, i.id) > (" + b.Arg(f.after.K) + `::text COLLATE "C", ` + b.Arg(f.after.I) + "::uuid)"
	}
	return s + " ORDER BY i.sort_key, i.id LIMIT " + b.Arg(f.limit)
}

type countAllFrag struct {
	where sqlb.Fragment
	cycle uuid.UUID
}

func (f countAllFrag) Write(b *sqlb.Builder) string {
	return previewCountHead + f.where.Write(b) + " AND i.cycle_id = " + b.Arg(f.cycle) + unfinishedSQL
}

func (st PgCompletions) openCursor(ws, cycle uuid.UUID, tok string) (*previewCursor, error) {
	if tok == "" {
		return nil, nil
	}
	if st.Ring == nil {
		return nil, ErrNoCursorKey
	}
	p, err := st.Ring.Open(previewPurpose, previewBind(ws, cycle), tok)
	var c previewCursor
	if err != nil || json.Unmarshal(p, &c) != nil || c.I == uuid.Nil {
		return nil, ErrBadCursor
	}
	return &c, nil
}

// PreviewPage pages the unfinished issues the viewer may see, in the order of ix_issues_cycle_sort, and counts them. The page reads first+1 rows.
func (st PgCompletions) PreviewPage(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, c Cycle, first int, after string) (PreviewPage, error) {
	if st.Ring == nil {
		return PreviewPage{}, ErrNoCursorKey
	}
	cur, err := st.openCursor(c.WorkspaceID, c.ID, after)
	if err != nil {
		return PreviewPage{}, err
	}
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: "issue.read", Entity: "issue", Alias: "i", Mode: visibility.List})
	if err != nil || comp.DenyAll() {
		return PreviewPage{}, err
	}
	var out PreviewPage
	countSQL, countArgs := sqlb.Bind(countAllFrag{where: comp.Predicate(), cycle: c.ID}, 1)
	if err := q.QueryRow(ctx, countSQL, countArgs...).Scan(&out.Total); err != nil {
		return PreviewPage{}, err
	}
	pageSQL, pageArgs := sqlb.Bind(previewFrag{head: previewHeadOf(c.CapacityUnit), where: comp.Predicate(), cycle: c.ID, after: cur, limit: first + 1}, 1)
	rows, err := q.Query(ctx, pageSQL, pageArgs...)
	if err != nil {
		return PreviewPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PreviewIssue
		if err := rows.Scan(&p.ID, &p.Identifier, &p.Title, &p.StatusID, &p.StatusCategory, &p.sortKey, &p.Estimate, &p.AssigneeIDs); err != nil {
			return PreviewPage{}, err
		}
		out.Issues = append(out.Issues, p)
	}
	if err := rows.Err(); err != nil {
		return PreviewPage{}, err
	}
	if len(out.Issues) > first {
		out.Issues, out.HasNext = out.Issues[:first], true
	}
	if k := len(out.Issues); k > 0 {
		last, _ := json.Marshal(previewCursor{K: out.Issues[k-1].sortKey, I: out.Issues[k-1].ID})
		if out.EndCursor, err = st.Ring.Seal(previewPurpose, previewBind(c.WorkspaceID, c.ID), last); err != nil {
			return PreviewPage{}, err
		}
	}
	return out, nil
}
