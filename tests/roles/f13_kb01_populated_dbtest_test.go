//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// F13-KB-01 (R-2, R-10): the module rolls forward over a populated database. Live categories with one path exist before the files run; the dedupe file keeps the oldest row and suffixes
// the others, the unique path index then builds, a soft deleted twin is left alone, and the claim scan returns a due scheduled draft of a published article.
func TestF13KB01RollsForwardOnPopulatedDatabase(t *testing.T) {
	e := setupFS(t, copyWithout(t, "20261214120"))
	su := e.conn(t, "postgres", "draqen")
	w, u := wsA.String(), "md5('"+wsA.String()+"u1')::uuid"
	cat := func(id, slug, created, extra string) string {
		return `INSERT INTO kb_categories (id, workspace_id, slug, language, name, sort_key, path, created_at` + extra + `) VALUES (` + wq(id) + `, '` + w + `', '` + slug + `', 'en', 'N', 'a', 'billing', '` + created + `'` + map[bool]string{true: ", now()", false: ""}[extra != ""] + `)`
	}
	for _, s := range []string{
		`INSERT INTO users (id, kind, email, name, claimed_at) VALUES (` + u + `, 'human', 'owner@example.test', 'Owner', now())`,
		`INSERT INTO workspaces (id, slug, name, mode, security_policy, created_by_id) VALUES ('` + w + `', 'w1', 'W', 'cross_company', '{"v": 1}', ` + u + `)`,
		cat("c1", "billing", "2026-01-01", ""), cat("c2", "billing-a", "2026-01-02", ""), cat("c3", "billing-b", "2026-01-03", ""), cat("c4", "billing-d", "2026-01-04", ", deleted_at"),
	} {
		suExec(t, su, s)
	}
	e.mig = nil
	if n := e.migrateUp(t); n != 5 {
		t.Errorf("%d migrations applied, want the 5 files of 20261214120", n)
	}
	got := column(t, e, `SELECT string_agg(path, ',' ORDER BY created_at) FROM kb_categories WHERE workspace_id = $1`, wsA)
	want := "billing,billing~" + hex8(e, t, "c2") + ",billing~" + hex8(e, t, "c3") + ",billing"
	if got[0] != want {
		t.Errorf("paths after the roll forward: %s, want %s", got[0], want)
	}
	if n := column(t, e, `SELECT 'x' FROM pg_index WHERE indexrelid = 'ux_kb_categories_path'::regclass AND indisvalid`); len(n) != 1 {
		t.Errorf("the unique path index is not valid")
	}
}

func hex8(e *env, t *testing.T, id string) string {
	t.Helper()
	return column(t, e, `SELECT substr(`+wq(id)+`::text, 1, 8)`)[0]
}

// F13-KB-01 (R-10): the scan includes a published article with a due scheduled newer draft, and still skips deleted and not yet due rows.
func TestF13KB01ClaimScheduledDraftOfPublished(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	suLit(t, su, `INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) SELECT md5($1 || 'g' || n)::uuid, $1, 'en', 'article' FROM generate_series(1, 4) n;
	  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, audience, status, title, body_text, scheduled_publish_at, deleted_at) VALUES
	   (md5($1 || 'a1')::uuid, $1, md5($1 || 'g1')::uuid, 'en', 's1', 'e', 'internal', 'draft', 'T', 'x', now() - interval '1 minute', NULL),
	   (md5($1 || 'a2')::uuid, $1, md5($1 || 'g2')::uuid, 'en', 's2', 'e', 'internal', 'draft', 'T', 'x', now() - interval '1 minute', NULL),
	   (md5($1 || 'a3')::uuid, $1, md5($1 || 'g3')::uuid, 'en', 's3', 'e', 'internal', 'draft', 'T', 'x', now() + interval '1 day', NULL),
	   (md5($1 || 'a4')::uuid, $1, md5($1 || 'g4')::uuid, 'en', 's4', 'e', 'internal', 'draft', 'T', 'x', now() - interval '1 minute', now());
	  INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) SELECT md5($1 || 'v' || n)::uuid, $1, md5($1 || 'a' || n)::uuid, 1, 'published', 'T', '{}', 'x', 'internal' FROM generate_series(1, 4) n;
	  UPDATE kb_articles SET status = 'published', published_version_id = md5($1 || 'v' || right(slug, 1))::uuid, published_at = now() WHERE slug IN ('s1', 's3', 's4')`, wsA)
	sys := e.conn(t, "draqen_system", "draqen")
	rows, err := sys.Query(ctx, `SELECT r_id::text FROM planning.claim_due_kb_publications(10) ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s)
	}
	if len(ids) != 2 {
		t.Errorf("claimed %v, want the published and the draft article with a due schedule", ids)
	}
	if n := column(t, e, `SELECT 'x' FROM pg_proc p WHERE p.oid = 'planning.claim_due_kb_publications(int)'::regprocedure AND p.prosecdef AND pg_get_userbyid(p.proowner) = 'draqen_definer' AND p.proconfig = ARRAY['search_path=pg_catalog, pg_temp']`); len(n) != 1 {
		t.Errorf("the replaced claim function lost its owner, definer flag or search path")
	}
}
