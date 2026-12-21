//go:build dbtest

package roles

import (
	"testing"

	"github.com/google/uuid"
)

func f13Seed(t *testing.T, e *env) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	for _, ws := range []uuid.UUID{wsA, wsB} {
		// the fixture publishes articles wider than their category on purpose (the public views must hide them): the guard triggers are off inside one transaction
		suLit(t, su, `BEGIN; ALTER TABLE kb_articles DISABLE TRIGGER guard_published_audience_ins; ALTER TABLE kb_articles DISABLE TRIGGER guard_published_audience_upd; ALTER TABLE kb_categories DISABLE TRIGGER guard_published_audience;
		  INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (md5($1 || 'kg')::uuid, $1, 'en', 'article'), (md5($1 || 'kg2')::uuid, $1, 'en', 'article');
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
		  INSERT INTO kb_categories (id, workspace_id, slug, language, name, sort_key, path, audience, archived_at, deleted_at) VALUES
		   (md5($1 || 'kc3')::uuid, $1, 'arch', 'en', 'Arch', 'c', 'arch', 'public', now(), NULL), (md5($1 || 'kc4')::uuid, $1, 'gone', 'en', 'Gone', 'd', 'gone', 'public', NULL, now());
		  INSERT INTO kb_translation_groups (id, workspace_id, default_language, kind) VALUES (md5($1 || 'kg4')::uuid, $1, 'en', 'article'), (md5($1 || 'kg5')::uuid, $1, 'en', 'article');
		  INSERT INTO kb_articles (id, workspace_id, translation_group_id, language, slug, etag, category_id, audience, status, title, body_text) VALUES
		   (md5($1 || 'ka4')::uuid, $1, md5($1 || 'kg4')::uuid, 'en', 'in-arch', 'e', md5($1 || 'kc3')::uuid, 'internal', 'draft', 'A', 'x'),
		   (md5($1 || 'ka5')::uuid, $1, md5($1 || 'kg5')::uuid, 'en', 'in-gone', 'e', md5($1 || 'kc4')::uuid, 'internal', 'draft', 'G', 'x');
		  INSERT INTO kb_article_versions (id, workspace_id, article_id, version_no, state, title, body_json, body_text, audience) VALUES
		   (md5($1 || 'kv4')::uuid, $1, md5($1 || 'ka4')::uuid, 1, 'published', 'A', '{}', 'x', 'public'), (md5($1 || 'kv5')::uuid, $1, md5($1 || 'ka5')::uuid, 1, 'published', 'G', '{}', 'x', 'public');
		  UPDATE kb_articles SET audience = 'public', status = 'published', published_version_id = md5($1 || CASE slug WHEN 'in-arch' THEN 'kv4' ELSE 'kv5' END)::uuid, published_at = now() WHERE workspace_id = $1 AND slug IN ('in-arch', 'in-gone');
		  INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES ($1, 'en', 'old/arch', 'article', md5($1 || 'ka4')::uuid), ($1, 'en', 'old/gone', 'article', md5($1 || 'ka5')::uuid),
		   ($1, 'en', 'old-arch', 'category', md5($1 || 'kc3')::uuid), ($1, 'en', 'old-gone', 'category', md5($1 || 'kc4')::uuid);
		  INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES ($1, 'en', 'old/leak', 'article', md5($1 || 'ka3')::uuid);
		  INSERT INTO kb_slug_redirects (workspace_id, language, old_path, target_type, target_id) VALUES
		   ($1, 'en', 'old/invoices', 'article', md5($1 || 'ka')::uuid), ($1, 'en', 'old/hidden', 'article', md5($1 || 'ka2')::uuid),
		   ($1, 'en', 'old-billing', 'category', md5($1 || 'kc')::uuid), ($1, 'en', 'old-secret', 'category', md5($1 || 'kc2')::uuid),
		   ($1, 'en', 'old/dangling', 'article', gen_random_uuid()), ($1, 'de', 'old/invoices', 'article', md5($1 || 'ka')::uuid);
		  SET CONSTRAINTS ALL IMMEDIATE; ALTER TABLE kb_articles ENABLE TRIGGER guard_published_audience_ins; ALTER TABLE kb_articles ENABLE TRIGGER guard_published_audience_upd; ALTER TABLE kb_categories ENABLE TRIGGER guard_published_audience; COMMIT`, ws)
	}
}
