-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), unit F13-KB-01 (F13 R-3 and R-7, section 8.6). The public read of redirects for draqen_public, same pattern as kb_public_articles: the security_barrier view
-- kb_public_redirects (workspace, language, old_path, target_type, target_path) lists only rows whose target is public and published (an article: audience public, status published, not deleted; a
-- category: audience public, not deleted, not archived). The target path of an article is its category path and slug; an article in a category that is not public, archived or deleted is not listed at all (fail closed: its category path must not leak). The view owner is subject to FORCE ROW LEVEL SECURITY, so no row shows without
-- app.workspace_id. kb_public_redirect(ws, lang, old_path) is a SECURITY INVOKER wrapper that returns the target path.
-- NOT built: kb_public_record_event, kb_public_record_feedback and the helpers auth.kb_record_event and auth.kb_record_feedback they call (planned in the definer inventory, not defined by any
-- migration); the callee does not exist, so the wrappers are not created either.
-- +goose Up
CREATE VIEW kb_public_redirects WITH (security_barrier = true) AS
  SELECT r.workspace_id, r.language, r.old_path, r.target_type,
         CASE WHEN r.target_type = 'article' THEN coalesce(c.path || '/', '') || a.slug ELSE k.path END AS target_path
  FROM kb_slug_redirects r
  LEFT JOIN kb_articles a ON r.target_type = 'article' AND a.workspace_id = r.workspace_id AND a.id = r.target_id
  LEFT JOIN kb_categories c ON a.id IS NOT NULL AND c.workspace_id = a.workspace_id AND c.id = a.category_id AND c.audience = 'public' AND c.deleted_at IS NULL AND c.archived_at IS NULL
  LEFT JOIN kb_categories k ON r.target_type = 'category' AND k.workspace_id = r.workspace_id AND k.id = r.target_id
  WHERE (a.id IS NOT NULL AND a.audience = 'public' AND a.status = 'published' AND a.deleted_at IS NULL AND a.language = r.language AND (a.category_id IS NULL OR c.id IS NOT NULL))
     OR (k.id IS NOT NULL AND k.audience = 'public' AND k.deleted_at IS NULL AND k.archived_at IS NULL AND k.language = r.language);
CREATE FUNCTION kb_public_redirect(ws uuid, lang text, old_path text) RETURNS TABLE (target_path text)
LANGUAGE sql STABLE SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $f$
  SELECT v.target_path FROM public.kb_public_redirects v WHERE v.workspace_id = $1 AND v.language = $2 AND v.old_path = $3 LIMIT 1
$f$;
REVOKE ALL ON FUNCTION kb_public_redirect(uuid, text, text) FROM PUBLIC;
REVOKE ALL ON kb_public_redirects FROM PUBLIC;
GRANT SELECT ON kb_public_redirects TO draqen_public;
GRANT EXECUTE ON FUNCTION kb_public_redirect(uuid, text, text) TO draqen_public;
