//go:build dbtest

package article_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
)

// The schema owner stops being subject to RLS when FORCE is lifted inside the transaction (rolled back at the end), so these cases reach the
// immutability trigger itself: a workspace move is permanently invalid (23514), never a retryable 40001, whatever the isolation level and
// whatever guarded column changes with it.
func TestGuardWorkspaceMoveIsPermanentForARoleThatBypassesRLS(t *testing.T) {
	l, f := newGuardFixture(t, "move-bypass")
	other := uid("move-bypass/other")
	l.r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+other.String()+"', false);\nALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;\n"+
		"INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('"+other.String()+"', 'w-move-other', 'W', '{}');\nALTER TABLE workspaces FORCE ROW LEVEL SECURITY;")
	grpA, grpB, grpP, a, pubArticle, ver := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	spare := l.r.cat(t, l.ws, "Spare", kb.AudiencePublic, nil)
	setup := l.conn(t)
	for _, q := range []string{`BEGIN`, `ALTER TABLE kb_articles NO FORCE ROW LEVEL SECURITY`, `ALTER TABLE kb_translation_groups NO FORCE ROW LEVEL SECURITY`, `ALTER TABLE kb_article_versions NO FORCE ROW LEVEL SECURITY`, `SET CONSTRAINTS ALL DEFERRED`,
		"INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES ('" + grpA.String() + "', '" + l.ws.String() + "', 'en', 'article'), ('" + grpB.String() + "', '" + other.String() + "', 'en', 'article'), ('" + grpP.String() + "', '" + l.ws.String() + "', 'en', 'article')",
		"INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, category_id, audience, status, title, published_version_id, published_at) VALUES ('" +
			a.String() + "', '" + l.ws.String() + "', '" + grpA.String() + "', 'en', 'mv', 'e', '" + f.intl.ID.String() + "', 'internal', 'draft', 't', NULL, NULL)",
		"INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, category_id, audience, status, title) VALUES ('" + pubArticle.String() + "', '" + l.ws.String() + "', '" + grpP.String() + "', 'en', 'pv', 'e', '" + f.intl.ID.String() + "', 'internal', 'draft', 't')",
		"INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) VALUES ('" + ver.String() + "', '" + l.ws.String() + "', '" + pubArticle.String() + "', 1, 'published', 't', '{}', 'b', 'internal')",
		"UPDATE kb_articles SET status = 'published', published_version_id = '" + ver.String() + "', published_at = now() WHERE id = '" + pubArticle.String() + "'",
		`COMMIT`, `ALTER TABLE kb_article_versions FORCE ROW LEVEL SECURITY`, `ALTER TABLE kb_articles FORCE ROW LEVEL SECURITY`, `ALTER TABLE kb_translation_groups FORCE ROW LEVEL SECURITY`} {
		if err := l.try(setup, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	cases := []struct {
		name, sql string
		id        uuid.UUID
	}{
		{"category", `UPDATE kb_categories SET workspace_id = $2 WHERE id = $1`, spare.ID},
		{"category with a guarded column", `UPDATE kb_categories SET workspace_id = $2, audience = 'internal', parent_id = NULL WHERE id = $1`, spare.ID},
		{"article", "UPDATE kb_articles SET workspace_id = $2, translation_group_id = '" + grpB.String() + "', category_id = NULL WHERE id = $1", a},
		{"article with a guarded column", "UPDATE kb_articles SET workspace_id = $2, translation_group_id = '" + grpB.String() + "', category_id = NULL, audience = 'customers' WHERE id = $1", a},
		// a PUBLISHED article (published inside the transaction, rolled back with it) whose guarded columns change together with the move
		{"published article with a guarded column", "UPDATE kb_articles SET workspace_id = $2, translation_group_id = '" + grpB.String() + "', category_id = NULL, audience = 'customers' WHERE id = $1", pubArticle},
	}
	for _, iso := range []string{"READ COMMITTED", "REPEATABLE READ", "SERIALIZABLE"} {
		for _, c := range cases {
			cn := l.conn(t)
			for _, q := range []string{`BEGIN ISOLATION LEVEL ` + iso, `ALTER TABLE kb_categories NO FORCE ROW LEVEL SECURITY`, `ALTER TABLE kb_articles NO FORCE ROW LEVEL SECURITY`, `ALTER TABLE kb_article_versions NO FORCE ROW LEVEL SECURITY`,
				`SET CONSTRAINTS ALL DEFERRED`, `DELETE FROM kb_article_versions WHERE id = '` + ver.String() + `'`, `SELECT count(*) FROM kb_categories`} {
				if err := l.try(cn, q); err != nil {
					t.Fatalf("%s %s: %s: %v", iso, c.name, q, err)
				}
			}
			err := l.try(cn, c.sql, c.id, other)
			_ = l.try(cn, `ROLLBACK`)
			refused(t, err, "ck_kb_workspace_immutable")
		}
	}
}
