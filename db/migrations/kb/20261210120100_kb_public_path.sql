-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), written by F10 (F10-92, data-model 04 section 19 step 17 and 14.1). The read path of the public KB site for the login role draqen_public, which has no table grant and
-- is not BYPASSRLS: SELECT on two security_barrier views (published public articles and public categories, without owner, review and internal columns) and EXECUTE on the SECURITY INVOKER
-- wrapper kb_public_search(ws, q, lang, lim). The Lambda sets app.workspace_id from auth.resolve_kb_site (identity auth set); a wrong id still reaches only public published rows of that workspace.
-- The views belong to the migration role, which FORCE ROW LEVEL SECURITY subjects to the tenant policy, so no row is visible without the workspace setting. The policies public_read on
-- kb_articles and kb_categories (TO draqen_public, filtered to public rows) are the data model's defence in depth.
-- NOT here (OPEN items of the PR): kb_public_redirects and kb_public_redirect (kb_slug_redirects is a table of KB-01), kb_public_record_event and kb_public_record_feedback and the auth.kb_record_*
-- helpers (they write kb_event_buffer, a table of KB-01), and the F13 wrappers of 084. Grants: SELECT on the views and EXECUTE on kb_public_search for draqen_public.
-- +goose Up
CREATE POLICY public_read ON kb_articles FOR SELECT TO draqen_public USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid AND audience = 'public' AND status = 'published' AND deleted_at IS NULL);
CREATE POLICY public_read ON kb_categories FOR SELECT TO draqen_public USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid AND audience = 'public' AND deleted_at IS NULL AND archived_at IS NULL);
CREATE VIEW kb_public_categories WITH (security_barrier = true) AS
  SELECT id, workspace_id, parent_id, slug, language, translation_group_id, name, description, icon, sort_key, article_count, path, depth
  FROM kb_categories WHERE audience = 'public' AND deleted_at IS NULL AND archived_at IS NULL;
CREATE VIEW kb_public_articles WITH (security_barrier = true) AS
  SELECT id, workspace_id, category_id, translation_group_id, language, slug, title, summary, body_json, body_text, tags, search_config, search, published_at, etag, updated_at
  FROM kb_articles WHERE audience = 'public' AND status = 'published' AND deleted_at IS NULL;
CREATE FUNCTION kb_public_search(ws uuid, q text, lang text, lim int) RETURNS TABLE (id uuid, category_id uuid, language text, slug text, title text, summary text, rank real)
LANGUAGE sql STABLE SECURITY INVOKER SET search_path = pg_catalog, public AS $f$
  SELECT a.id, a.category_id, a.language, a.slug, a.title, a.summary, ts_rank_cd(a.search, websearch_to_tsquery(a.search_config, q))
  FROM public.kb_public_articles a
  WHERE a.workspace_id = ws AND a.language = lang AND a.search @@ websearch_to_tsquery(a.search_config, q)
  ORDER BY 7 DESC, a.id LIMIT least(greatest(lim, 1), 50)
$f$;
REVOKE ALL ON FUNCTION kb_public_search(uuid, text, text, int) FROM PUBLIC;
REVOKE ALL ON kb_public_categories, kb_public_articles FROM PUBLIC;
GRANT SELECT ON kb_public_categories, kb_public_articles TO draqen_public;
GRANT EXECUTE ON FUNCTION kb_public_search(uuid, text, text, int) TO draqen_public;
