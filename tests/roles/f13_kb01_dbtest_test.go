//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F13-KB-01 (R-2, R-3, R-4, R-7, R-9, R-10): kb_slug_redirects and the UNLOGGED kb_event_buffer, the view kb_public_redirects and the wrapper kb_public_redirect, and the three indexes.
func TestF13KB01Shape(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	for _, tb := range []string{"kb_slug_redirects", "kb_event_buffer"} {
		if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tb); got[0] != "truetrue" {
			t.Errorf("%s row level security %s", tb, got[0])
		}
		if n := column(t, e, `SELECT 'x' FROM pg_policy WHERE polrelid = $1::regclass AND polname = 'ws_isolation' AND polpermissive AND polcmd = '*' AND polroles = '{0}'`, tb); len(n) != 1 {
			t.Errorf("%s: ws_isolation is missing", tb)
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_class WHERE oid = 'kb_event_buffer'::regclass AND relpersistence = 'u'`); len(n) != 1 {
		t.Errorf("kb_event_buffer is not UNLOGGED")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_class WHERE oid = 'kb_slug_redirects'::regclass AND relpersistence = 'p'`); len(n) != 1 {
		t.Errorf("kb_slug_redirects is not logged")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'kb_slug_redirects'::regclass AND contype = 'p' AND pg_get_constraintdef(oid) = 'PRIMARY KEY (workspace_id, language, old_path)'`); len(n) != 1 {
		t.Errorf("kb_slug_redirects primary key")
	}
	for _, ix := range []string{"ix_kb_event_buffer_created|(created_at)", "ux_kb_categories_path|UNIQUE INDEX", "ix_kb_articles_title_lower_trgm|gin_trgm_ops", "ix_kb_articles_scheduled_any|WHERE ((scheduled_publish_at IS NOT NULL) AND (deleted_at IS NULL))"} {
		name, frag := ix[:indexOf(ix, '|')], ix[indexOf(ix, '|')+1:]
		if n := column(t, e, `SELECT 'x' FROM pg_indexes WHERE indexname = $1 AND indexdef LIKE '%' || $2 || '%'`, name, frag); len(n) != 1 {
			t.Errorf("index %s (%s) missing or different", name, frag)
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_proc p WHERE p.proname = 'kb_public_redirect' AND NOT p.prosecdef AND p.proconfig = ARRAY['search_path=pg_catalog, pg_temp']`); len(n) != 1 {
		t.Errorf("kb_public_redirect is not SECURITY INVOKER with the closed search path")
	}
	for _, f := range []string{"kb_public_record_event", "kb_public_record_feedback"} {
		if n := column(t, e, `SELECT 'x' FROM pg_proc WHERE proname = $1`, f); len(n) != 0 {
			t.Errorf("%s exists: it is blocked on auth.kb_record_*", f)
		}
	}
	for _, r := range []string{"draqen_public", "draqen_worker", "draqen_system", "draqen_authn", "draqen_reporting", "draqen_definer"} {
		for _, tb := range []string{"kb_slug_redirects", "kb_event_buffer"} {
			if n := column(t, e, `SELECT 'x' WHERE has_table_privilege($1, $2, 'SELECT,INSERT,UPDATE,DELETE') OR has_table_privilege($1, $2, 'SELECT')`, r, tb); len(n) != 0 {
				t.Errorf("%s holds a privilege on %s", r, tb)
			}
		}
	}
	if n := column(t, e, `SELECT 'x' WHERE has_table_privilege('draqen_public', 'kb_public_redirects', 'SELECT') AND has_function_privilege('draqen_public', 'kb_public_redirect(uuid,text,text)', 'EXECUTE') AND NOT has_function_privilege('draqen_app', 'kb_public_redirect(uuid,text,text)', 'EXECUTE')`); len(n) != 1 {
		t.Errorf("grants of the public redirect path")
	}
}

func indexOf(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func TestF13KB01Behaviour(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	for _, ws := range []uuid.UUID{wsA, wsB} {
		suLit(t, su, `INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (md5($1 || 'kg')::uuid, $1, 'en', 'article'), (md5($1 || 'kg2')::uuid, $1, 'en', 'article');
		  INSERT INTO kb_categories (id, workspace_id, slug, language, name, sort_key, path, audience) VALUES (md5($1 || 'kc')::uuid, $1, 'billing', 'en', 'Billing', 'a', 'billing', 'public'), (md5($1 || 'kc2')::uuid, $1, 'secret', 'en', 'Secret', 'b', 'secret', 'internal');
		  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, category_id, audience, status, title, body_text) VALUES
		   (md5($1 || 'ka')::uuid, $1, md5($1 || 'kg')::uuid, 'en', 'invoices', 'e', md5($1 || 'kc')::uuid, 'internal', 'draft', 'Invoices', 'x'),
		   (md5($1 || 'ka2')::uuid, $1, md5($1 || 'kg2')::uuid, 'en', 'hidden', 'e', md5($1 || 'kc')::uuid, 'internal', 'draft', 'Hidden', 'x');
		  INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) VALUES (md5($1 || 'kv')::uuid, $1, md5($1 || 'ka')::uuid, 1, 'published', 'Invoices', '{}', 'x', 'public');
		  UPDATE kb_articles SET audience = 'public', status = 'published', published_version_id = md5($1 || 'kv')::uuid, published_at = now() WHERE id = md5($1 || 'ka')::uuid;
		  INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES
		   ($1, 'en', 'old/invoices', 'article', md5($1 || 'ka')::uuid), ($1, 'en', 'old/hidden', 'article', md5($1 || 'ka2')::uuid),
		   ($1, 'en', 'old-billing', 'category', md5($1 || 'kc')::uuid), ($1, 'en', 'old-secret', 'category', md5($1 || 'kc2')::uuid),
		   ($1, 'en', 'old/dangling', 'article', gen_random_uuid()), ($1, 'de', 'old/invoices', 'article', md5($1 || 'ka')::uuid)`, ws)
	}
	pub := e.conn(t, "draqen_public", "draqen")
	pubQ := func(ws uuid.UUID, q string, args ...any) []string {
		tx, err := pub.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if ws != uuid.Nil {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, ws.String()); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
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
	if got := pubQ(wsA, `SELECT old_path || '>' || target_path FROM kb_public_redirects ORDER BY 1`); len(got) != 2 || got[0] != "old-billing>billing" || got[1] != "old/invoices>billing/invoices" {
		t.Errorf("kb_public_redirects shows %v, want only the public published targets", got)
	}
	if got := pubQ(wsB, `SELECT count(*)::text FROM kb_public_redirects WHERE workspace_id = $1`, wsA); got[0] != "0" {
		t.Errorf("tenant B context reaches %s redirects of tenant A", got[0])
	}
	if got := pubQ(uuid.Nil, `SELECT count(*)::text FROM kb_public_redirects`); got[0] != "0" {
		t.Errorf("no context reaches %s redirects", got[0])
	}
	if got := pubQ(wsA, `SELECT target_path FROM kb_public_redirect($1, 'en', 'old/invoices')`, wsA); len(got) != 1 || got[0] != "billing/invoices" {
		t.Errorf("kb_public_redirect resolved %v", got)
	}
	for _, p := range []string{"old/hidden", "old-secret", "old/dangling", "nope"} {
		if got := pubQ(wsA, `SELECT target_path FROM kb_public_redirect($1, 'en', $2)`, wsA, p); len(got) != 0 {
			t.Errorf("kb_public_redirect(%s) resolved %v for a non-public target", p, got)
		}
	}
	if got := pubQ(wsA, `SELECT target_path FROM kb_public_redirect($1, 'en', 'old/invoices')`, wsB); len(got) != 0 {
		t.Errorf("a foreign workspace id resolved %v", got)
	}
	// the public article is unpublished: its redirect disappears
	suLit(t, su, `UPDATE kb_articles SET status = 'archived' WHERE id = md5($1 || 'ka')::uuid`, wsA)
	if got := pubQ(wsA, `SELECT target_path FROM kb_public_redirect($1, 'en', 'old/invoices')`, wsA); len(got) != 0 {
		t.Errorf("an unpublished target still redirects: %v", got)
	}
	for _, q := range []string{`SELECT count(*) FROM kb_slug_redirects`, `SELECT count(*) FROM kb_event_buffer`, `INSERT INTO kb_event_buffer (workspace_id, article_id, kind, channel) VALUES (gen_random_uuid(), gen_random_uuid(), 'view', 'public')`} {
		_, err := pub.Exec(ctx, q)
		expectRefused(t, "public: "+q, err, "42501")
	}

	// RLS isolation and the checks of the two tables
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	var own, other int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM kb_slug_redirects`).Scan(&own)
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1`, wsB).Scan(&other)
	_, err := tx.Exec(ctx, `INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES ($1, 'en', 'x', 'article', gen_random_uuid())`, wsB)
	done()
	if own != 6 || other != 0 {
		t.Errorf("tenant A sees %d own and %d foreign redirects", own, other)
	}
	if sqlState(err) != "42501" {
		t.Errorf("insert of a redirect for another workspace: %v", err)
	}
	tx, done = issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	_, err = tx.Exec(ctx, `INSERT INTO kb_event_buffer (workspace_id, article_id, kind, channel) VALUES ($1, gen_random_uuid(), 'view', 'public')`, wsA)
	done()
	expectRefused(t, "draqen_app writes the event buffer", err, "42501")
	expectRefused(t, "bad redirect target type", func() error {
		_, err := su.Exec(ctx, `INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES ($1, 'en', 'y', 'page', gen_random_uuid())`, wsA)
		return err
	}(), "23514")
	for _, kind := range []string{"view", "helpful_yes", "helpful_no", "search_click", "deflected", "inserted", "helpful_yes_undo", "helpful_no_undo"} {
		if _, err := su.Exec(ctx, `INSERT INTO kb_event_buffer (workspace_id, article_id, kind, channel) VALUES ($1, gen_random_uuid(), $2, 'agent')`, wsA, kind); err != nil {
			t.Errorf("kind %s refused: %v", kind, err)
		}
	}
	expectRefused(t, "bad event kind", func() error {
		_, err := su.Exec(ctx, `INSERT INTO kb_event_buffer (workspace_id, article_id, kind, channel) VALUES ($1, gen_random_uuid(), 'click', 'public')`, wsA)
		return err
	}(), "23514")
	expectRefused(t, "bad event channel", func() error {
		_, err := su.Exec(ctx, `INSERT INTO kb_event_buffer (workspace_id, article_id, kind, channel) VALUES ($1, gen_random_uuid(), 'view', 'email')`, wsA)
		return err
	}(), "23514")
	// the drain role reads and deletes, nothing else
	roll := e.conn(t, "draqen_rollup", "draqen")
	rtx, err := roll.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer rtx.Rollback(ctx)
	if _, err := rtx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String()); err != nil {
		t.Fatal(err)
	}
	tag, err := rtx.Exec(ctx, `DELETE FROM kb_event_buffer WHERE id IN (SELECT id FROM kb_event_buffer ORDER BY id LIMIT 3)`)
	if err != nil || tag.RowsAffected() != 3 {
		t.Errorf("drain delete: %v %d", err, tag.RowsAffected())
	}
}

func init() {
	for _, tb := range []string{"kb_slug_redirects", "kb_event_buffer"} {
		for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_definer"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				allowed := (tb == "kb_slug_redirects" && r == "draqen_app") || (tb == "kb_event_buffer" && r == "draqen_rollup" && (priv == "SELECT" || priv == "DELETE"))
				matrix = append(matrix, want{role: r, rel: tb, priv: priv, allowed: allowed})
			}
		}
	}
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_definer"} {
		matrix = append(matrix, want{role: r, rel: "kb_public_redirects", priv: "SELECT", allowed: r == "draqen_public"}, want{role: r, rel: "kb_public_redirects", priv: "INSERT"})
	}
}
