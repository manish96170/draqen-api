package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

type frag func(b *sqlb.Builder) string

func (f frag) Write(b *sqlb.Builder) string { return f(b) }

const getHead = `SELECT ` + headCols + ` FROM kb_articles a LEFT JOIN kb_categories c ON c.workspace_id = a.workspace_id AND c.id = a.category_id WHERE a.workspace_id = `

// Get reads one article. A viewer gets it only through the audience predicate (published, live, readable audience and category chain,
// scopes). draftView is the internal author's view: any live article, with its working draft; the caller checked the author atoms.
func (PgStore) Get(ctx context.Context, q db.Querier, ws uuid.UUID, v visibility.Viewer, draftView bool, id uuid.UUID) (Article, error) {
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		sql := getHead + b.Arg(ws) + " AND a.id = " + b.Arg(id)
		if draftView {
			return sql + " AND a.deleted_at IS NULL"
		}
		return sql + " AND " + visibility.Apply(b, v, "a")
	}), 1)
	a, err := scanHead(q.QueryRow(ctx, stmt, args...))
	if err != nil {
		return Article{}, missing(err)
	}
	if !draftView {
		a.Tags = readerTags(v, a.Tags)
		return a, nil
	}
	a.Draft, err = readDraft(ctx, q, ws, a.DraftVersionID)
	return a, err
}

// readerTags strips the internal labels (tags starting with an underscore) from what a customer or the public sees (F13 6).
func readerTags(v visibility.Viewer, tags []string) []string {
	if v.CanSeeInternal() {
		return tags
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if len(t) == 0 || t[0] != '_' {
			out = append(out, t)
		}
	}
	return out
}

// Siblings lists the published, visible translations of a group (RULE-27), one row per language.
func (PgStore) Siblings(ctx context.Context, q db.Querier, ws uuid.UUID, v visibility.Viewer, group uuid.UUID) ([]TranslationRef, error) {
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return `SELECT a.id, a.language, a.status, a.title, coalesce(c.path || '/', '') || a.slug` + sqlSiblingsFrom + b.Arg(ws) +
			" AND a.translation_group_id = " + b.Arg(group) + " AND " + visibility.Apply(b, v, "a") + " ORDER BY a.language"
	}), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TranslationRef
	for rows.Next() {
		var t TranslationRef
		if err = rows.Scan(&t.ArticleID, &t.Language, &t.Status, &t.Title, &t.Path); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
