package article

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// List reads one page. An author sees every live article (deleted ones with include_deleted); every other viewer only the rows the audience
// predicate lets through (visibility.Apply). It returns the rows and, per row, the sort value as text for the cursor.
func (PgStore) List(ctx context.Context, q db.Querier, ws uuid.UUID, v visibility.Viewer, author bool, in ListSpec) ([]Summary, []string, error) {
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string { return listSQL(b, ws, v, author, in) }), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []Summary
	var sorts []string
	for rows.Next() {
		var s Summary
		var aud, st, sort string
		if err = rows.Scan(&s.ID, &s.WorkspaceID, &s.Title, &s.Summary, &s.Slug, &s.Path, &s.Language, &aud, &st, &s.CategoryID, &s.Tags,
			&s.PublishedAt, &s.UpdatedAt, &s.Version, &s.OwnerID, &s.ReviewDueAt, &s.ViewCount, &s.HelpfulYes, &s.HelpfulNo, &sort); err != nil {
			return nil, nil, err
		}
		s.Audience, s.Status = kb.Audience(aud), kb.Status(st)
		s.Path = pathOf(s.Path, s.Slug)
		if !author {
			s.Tags, s.OwnerID, s.ReviewDueAt, s.ViewCount, s.HelpfulYes, s.HelpfulNo, s.Version = readerTags(v, s.Tags), nil, nil, 0, 0, 0, 0
			s.readerRow = true
		}
		out = append(out, s)
		sorts = append(sorts, sort)
	}
	return out, sorts, rows.Err()
}

func listSQL(b *sqlb.Builder, ws uuid.UUID, v visibility.Viewer, author bool, in ListSpec) string {
	o, f := in.Order, in.Query
	var w []string
	if author {
		if !f.IncludeDeleted {
			w = append(w, "a.deleted_at IS NULL")
		}
	} else {
		w = append(w, visibility.Apply(b, v, "a"))
	}
	w = append(w, filters(b, f, in.Now)...)
	op := ">"
	dir := "ASC"
	if o.Desc {
		op, dir = "<", "DESC"
	}
	if in.After != nil {
		w = append(w, "("+o.Expr+", a.id) "+op+" ("+b.Arg(in.After.Sort)+"::"+o.Cast+", "+b.Arg(in.After.ID)+"::uuid)")
	}
	sql := "SELECT " + sqlSummaryCols + ", (" + o.Expr + ")::text" + sqlSummaryFrom
	if f.DraftState != "" {
		sql += sqlDraftJoin
	}
	sql += " WHERE a.workspace_id = " + b.Arg(ws)
	for _, c := range w {
		sql += " AND (" + c + ")"
	}
	return sql + " ORDER BY " + o.Expr + " " + dir + ", a.id " + dir + " LIMIT " + b.Arg(in.Limit)
}

// filters are the query parameters of the contract; each is a separate AND term over an indexed column where one exists.
func filters(b *sqlb.Builder, f ListQuery, now time.Time) []string {
	var w []string
	if len(f.Statuses) > 0 {
		st := make([]string, len(f.Statuses))
		for i, s := range f.Statuses {
			st[i] = string(s)
		}
		w = append(w, "a.status = ANY("+b.Arg(st)+"::text[])")
	}
	eq := func(col string, val any) { w = append(w, col+" = "+b.Arg(val)) }
	if f.Audience != "" {
		eq("a.audience", string(f.Audience))
	}
	if f.CategoryID != nil {
		eq("a.category_id", *f.CategoryID)
	}
	if f.Language != "" {
		eq("a.language", f.Language)
	}
	if f.OwnerID != nil {
		eq("a.owner_id", *f.OwnerID)
	}
	if f.TranslationGroupID != nil {
		eq("a.translation_group_id", *f.TranslationGroupID)
	}
	if f.Tag != "" {
		w = append(w, "a.tags @> ARRAY["+b.Arg(strings.ToLower(f.Tag))+"]::text[]")
	}
	return append(w, moreFilters(b, f, now)...)
}

func moreFilters(b *sqlb.Builder, f ListQuery, now time.Time) []string {
	var w []string
	switch f.DraftState {
	case "none":
		w = append(w, "a.draft_version_id IS NULL")
	case "draft":
		w = append(w, "d.state = 'draft' AND d.review_state IS NULL")
	case "in_review":
		w = append(w, "d.state = 'in_review'")
	case "approved", "changes_requested":
		w = append(w, "d.review_state = "+b.Arg(f.DraftState))
	}
	switch f.ReviewDue {
	case "overdue":
		w = append(w, "a.status = 'published' AND a.review_due_at < "+b.Arg(now))
	case "next_30d":
		w = append(w, "a.status = 'published' AND a.review_due_at >= "+b.Arg(now)+" AND a.review_due_at < "+b.Arg(now.AddDate(0, 0, 30)))
	}
	if f.NeedsTranslationTo != "" {
		w = append(w, sqlNoSibling+b.Arg(f.NeedsTranslationTo)+")")
	}
	if f.StaleTranslation {
		w = append(w, sqlStaleSource)
	}
	if f.Q != "" {
		p := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(f.Q)) + "%"
		a := b.Arg(p)
		w = append(w, "lower(a.title) LIKE "+a+" OR lower(a.slug) LIKE "+a)
	}
	return w
}
