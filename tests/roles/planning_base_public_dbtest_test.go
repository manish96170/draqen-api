//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F10-92: the public KB read path and the reporting views.
func TestPlanningBasePublicPath(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	var err error
	// the public KB path: published public articles of the context workspace through the views and the search wrapper, nothing else
	suLit(t, su, `INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (md5($1 || 'kg')::uuid, $1, 'en', 'article');
	  INSERT INTO kb_categories (id, workspace_id, slug, language, name, sort_key, path) VALUES (md5($1 || 'kc')::uuid, $1, 'general', 'en', 'General', 'a', 'general');
	  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, category_id, audience, status, title, body_text, published_at) VALUES (md5($1 || 'ka')::uuid, $1, md5($1 || 'kg')::uuid, 'en', 'hello', 'e', md5($1 || 'kc')::uuid, 'internal', 'draft', 'Hello world', 'greetings', NULL)`, wsA)
	pub := e.conn(t, "draqen_public", "draqen")
	pubCount := func(ws uuid.UUID, q string) int {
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
		var c int
		if err := tx.QueryRow(ctx, q).Scan(&c); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return c
	}
	if c := pubCount(wsA, `SELECT count(*) FROM kb_public_articles`); c != 0 {
		t.Errorf("a draft internal article is public: %d", c)
	}
	if err := suLitErr(su, `INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) VALUES (md5($1 || 'kv')::uuid, $1, md5($1 || 'ka')::uuid, 1, 'published', 'Hello world', '{}', 'greetings', 'public');
	  UPDATE kb_articles SET audience = 'public', status = 'published', published_version_id = md5($1 || 'kv')::uuid, published_at = now() WHERE id = md5($1 || 'ka')::uuid`, wsA); err != nil {
		t.Fatal(err)
	}
	if c := pubCount(wsA, `SELECT count(*) FROM kb_public_articles`); c != 1 {
		t.Errorf("public article not visible: %d", c)
	}
	if c := pubCount(wsB, `SELECT count(*) FROM kb_public_articles`); c != 0 {
		t.Errorf("tenant B context reaches tenant A articles: %d", c)
	}
	if c := pubCount(uuid.Nil, `SELECT count(*) FROM kb_public_articles`); c != 0 {
		t.Errorf("no context reaches %d public articles", c)
	}
	if c := pubCount(wsA, `SELECT count(*) FROM kb_public_search('`+wsA.String()+`', 'greetings', 'en', 5)`); c != 1 {
		t.Errorf("public search found %d articles", c)
	}
	if c := pubCount(wsA, `SELECT count(*) FROM kb_public_categories`); c != 1 {
		t.Errorf("public categories: %d", c)
	}
	_, err = pub.Exec(ctx, `SELECT count(*) FROM kb_articles`)
	expectRefused(t, "public reads the table", err, "42501")
	// the reporting views are the only surface of draqen_reporting
	rep := e.conn(t, "draqen_reporting", "draqen")
	if _, err := rep.Exec(ctx, `SELECT count(*) FROM reporting.daily_issue_stats`); err != nil {
		t.Errorf("reporting view: %v", err)
	}
	_, err = rep.Exec(ctx, `SELECT count(*) FROM daily_issue_stats`)
	expectRefused(t, "reporting reads the rollup table", err, "42501")
}
