//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

func f13ClaimSeed(t *testing.T, e *env) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	suLit(t, su, `INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) SELECT md5($1 || 'g' || n)::uuid, $1, 'en', 'article' FROM generate_series(1, 5) n;
	  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, audience, status, title, body_text, scheduled_publish_at, deleted_at) VALUES
	   (md5($1 || 'a1')::uuid, $1, md5($1 || 'g1')::uuid, 'en', 's1', 'e', 'internal', 'draft', 'T', 'x', now() - interval '3 minutes', NULL),
	   (md5($1 || 'a2')::uuid, $1, md5($1 || 'g2')::uuid, 'en', 's2', 'e', 'internal', 'draft', 'T', 'x', now() - interval '2 minutes', NULL),
	   (md5($1 || 'a3')::uuid, $1, md5($1 || 'g3')::uuid, 'en', 's3', 'e', 'internal', 'draft', 'T', 'x', now() + interval '1 day', NULL),
	   (md5($1 || 'a4')::uuid, $1, md5($1 || 'g4')::uuid, 'en', 's4', 'e', 'internal', 'draft', 'T', 'x', now() - interval '1 minute', now()),
	   (md5($1 || 'a5')::uuid, $1, md5($1 || 'g5')::uuid, 'en', 's5', 'e', 'internal', 'draft', 'T', 'x', now() - interval '1 hour', NULL);
	  INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) VALUES
	   (md5($1 || 'v1')::uuid, $1, md5($1 || 'a1')::uuid, 1, 'published', 'T', '{}', 'x', 'internal'), (md5($1 || 'v2')::uuid, $1, md5($1 || 'a1')::uuid, 2, 'draft', 'T2', '{}', 'x', 'internal');
	  UPDATE kb_articles SET status = 'published', published_version_id = md5($1 || 'v1')::uuid, draft_version_id = md5($1 || 'v2')::uuid, published_at = now() WHERE id = md5($1 || 'a1')::uuid`, wsA)
}

func claimIDs(t *testing.T, e *env, limit string) []string {
	t.Helper()
	sys := e.conn(t, "draqen_system", "draqen")
	rows, err := sys.Query(context.Background(), `SELECT r_workspace::text || '/' || r_id::text FROM planning.claim_due_kb_publications(`+limit+`)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// F13-KB-01 (R-10): the scan returns a published article with a due scheduled draft, skips deleted and not yet due rows, orders oldest first and honours the limit.
func TestF13KB01ClaimScan(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	f13ClaimSeed(t, e)
	id := func(tag string) string {
		return column(t, e, `SELECT $1::text || '/' || md5($1::text || $2)::uuid::text`, wsA.String(), tag)[0]
	}
	got := claimIDs(t, e, "10")
	if want := []string{id("a5"), id("a1"), id("a2")}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("claimed %v, want a5 (oldest), a1 (published with a due draft), a2; not a3 (not due) nor a4 (deleted)", got)
	}
	if two := claimIDs(t, e, "2"); len(two) != 2 || two[0] != got[0] || two[1] != got[1] {
		t.Errorf("limit 2 returned %v", two)
	}
}

// F13-KB-01: owner, search path, definer flag, two result columns and EXECUTE for draqen_system only.
func TestF13KB01ClaimFunctionShape(t *testing.T) {
	e := setup(t)
	if n := column(t, e, `SELECT 'x' FROM pg_proc p WHERE p.oid = 'planning.claim_due_kb_publications(int)'::regprocedure AND p.prosecdef AND pg_get_userbyid(p.proowner) = 'draqen_definer'
	  AND p.proconfig = ARRAY['search_path=pg_catalog, pg_temp'] AND p.proargnames = ARRAY['p_limit', 'r_workspace', 'r_id'] AND obj_description(p.oid, 'pg_proc') LIKE '%must clear scheduled_publish_at%'`); len(n) != 1 {
		t.Errorf("owner, definer flag, search path, result columns or comment of the claim function")
	}
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance", "draqen_definer"} {
		if n := column(t, e, `SELECT 'x' WHERE has_function_privilege($1, 'planning.claim_due_kb_publications(int)', 'EXECUTE')`, r); len(n) != 0 && r != "draqen_definer" {
			t.Errorf("%s may execute the claim function", r)
		}
	}
	if n := column(t, e, `SELECT 'x' WHERE has_function_privilege('draqen_system', 'planning.claim_due_kb_publications(int)', 'EXECUTE')`); len(n) != 1 {
		t.Errorf("draqen_system may not execute the claim function")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_proc p, aclexplode(p.proacl) a WHERE p.oid = 'planning.claim_due_kb_publications(int)'::regprocedure AND a.grantee = 0`); len(n) != 0 {
		t.Errorf("PUBLIC holds EXECUTE")
	}
}
