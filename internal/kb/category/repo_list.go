package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/visibility"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

const listHead = `SELECT ` + catCols + ` FROM kb_categories c WHERE c.workspace_id = `

type listStmt func(b *sqlb.Builder) string

func (f listStmt) Write(b *sqlb.Builder) string { return f(b) }

// List is the reader of the category tree: only rows the viewer may read (visibility.Category applies the audience, scope, archive and
// ancestor rules), sorted by sort_key, at most MaxCategoriesPerLanguage rows per language, which create enforces (RULE-16), so nothing is truncated.
func (PgStore) List(ctx context.Context, q db.Querier, ws uuid.UUID, v visibility.Viewer, in ListQuery) ([]kb.Category, error) {
	stmt, args := sqlb.Bind(listStmt(func(b *sqlb.Builder) string { return listSQL(b, ws, v, in) }), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []kb.Category
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func listSQL(b *sqlb.Builder, ws uuid.UUID, v visibility.Viewer, in ListQuery) string {
	sql := listHead + b.Arg(ws) + " AND " + visibility.ApplyCategory(b, v, "c")
	langs := v.Languages
	if in.Language != "" {
		langs = []string{in.Language}
	}
	if len(langs) > 0 {
		sql += " AND c.language = ANY(" + b.Arg(langs) + "::text[])"
	}
	if in.Audience != "" {
		sql += " AND c.audience = " + b.Arg(string(in.Audience))
	}
	if in.ExcludeEmpty {
		sql += " AND c.article_count > 0"
	}
	return sql + " ORDER BY c.sort_key, c.id"
}
