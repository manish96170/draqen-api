//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func f13Seed(t *testing.T, e *env) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	for _, ws := range []uuid.UUID{wsA, wsB} {
		suLit(t, su, `INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (md5($1 || 'kg')::uuid, $1, 'en', 'article'), (md5($1 || 'kg2')::uuid, $1, 'en', 'article');
		  INSERT INTO kb_categories (id, workspace_id, slug, language, name, sort_key, path, audience) VALUES (md5($1 || 'kc')::uuid, $1, 'billing', 'en', 'Billing', 'a', 'billing', 'public'), (md5($1 || 'kc2')::uuid, $1, 'secret', 'en', 'Secret', 'b', 'secret', 'internal');
		  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, category_id, audience, status, title, body_text) VALUES
		   (md5($1 || 'ka')::uuid, $1, md5($1 || 'kg')::uuid, 'en', 'invoices', 'e', md5($1 || 'kc')::uuid, 'internal', 'draft', 'Invoices', 'x'),
		   (md5($1 || 'ka2')::uuid, $1, md5($1 || 'kg2')::uuid, 'en', 'hidden', 'e', md5($1 || 'kc')::uuid, 'internal', 'draft', 'Hidden', 'x');
		  INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) VALUES (md5($1 || 'kv')::uuid, $1, md5($1 || 'ka')::uuid, 1, 'published', 'Invoices', '{}', 'x', 'public');
		  UPDATE kb_articles SET audience = 'public', status = 'published', published_version_id = md5($1 || 'kv')::uuid, published_at = now() WHERE id = md5($1 || 'ka')::uuid;
		  INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (md5($1 || 'kg3')::uuid, $1, 'en', 'article');
		  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, category_id, audience, status, title, body_text, published_at) VALUES
		   (md5($1 || 'ka3')::uuid, $1, md5($1 || 'kg3')::uuid, 'en', 'leak', 'e', md5($1 || 'kc2')::uuid, 'public', 'draft', 'Leak', 'x', NULL);
		  INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) VALUES (md5($1 || 'kv3')::uuid, $1, md5($1 || 'ka3')::uuid, 1, 'published', 'Leak', '{}', 'x', 'public');
		  UPDATE kb_articles SET status = 'published', published_version_id = md5($1 || 'kv3')::uuid, published_at = now() WHERE id = md5($1 || 'ka3')::uuid;
		  INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES ($1, 'en', 'old/leak', 'article', md5($1 || 'ka3')::uuid);
		  INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES
		   ($1, 'en', 'old/invoices', 'article', md5($1 || 'ka')::uuid), ($1, 'en', 'old/hidden', 'article', md5($1 || 'ka2')::uuid),
		   ($1, 'en', 'old-billing', 'category', md5($1 || 'kc')::uuid), ($1, 'en', 'old-secret', 'category', md5($1 || 'kc2')::uuid),
		   ($1, 'en', 'old/dangling', 'article', gen_random_uuid()), ($1, 'de', 'old/invoices', 'article', md5($1 || 'ka')::uuid)`, ws)
	}
}

func TestF13KB01Redirects(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	f13Seed(t, e)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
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
	if got := pubQ(wsB, `SELECT count(*)::text FROM kb_public_redirects WHERE workspace_id = $1`, wsA); got[0] != "0" || pubQ(uuid.Nil, `SELECT 'x' FROM kb_public_redirects`) != nil {
		t.Errorf("a foreign or empty workspace context reaches redirects of tenant A: %s", got[0])
	}
	if got := pubQ(wsA, `SELECT target_path FROM kb_public_redirect($1, 'en', 'old/invoices')`, wsA); len(got) != 1 || got[0] != "billing/invoices" {
		t.Errorf("kb_public_redirect resolved %v", got)
	}
	for _, p := range []string{"old/hidden", "old-secret", "old/leak", "old/dangling", "nope"} {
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
}

func TestF13KB01Tables(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	f13Seed(t, e)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	// RLS isolation and the checks of the two tables
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	var own, other int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM kb_slug_redirects`).Scan(&own)
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1`, wsB).Scan(&other)
	_, err := tx.Exec(ctx, `INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES ($1, 'en', 'x', 'article', gen_random_uuid())`, wsB)
	done()
	if own != 7 || other != 0 {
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
