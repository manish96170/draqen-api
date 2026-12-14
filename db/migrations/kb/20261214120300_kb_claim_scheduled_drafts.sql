-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), unit F13-KB-01 (F13 R-10). planning.claim_due_kb_publications no longer excludes published articles: a published article can carry a scheduled newer draft, so the scan is
-- every live article with a due scheduled_publish_at, whatever its status (same predicate as the new index ix_kb_articles_scheduled_any). Same signature, owner, search path and grants (EXECUTE for
-- draqen_system only). The function is owned by draqen_definer, so it is replaced inside the SET LOCAL ROLE window (CREATE on schema planning lent and taken back; the COMMENT must run as the owner too; this file is listed in
-- tools/lint/migrationlint/roleswitch.go, OWNER item of the PR). The publish worker must clear scheduled_publish_at when it publishes, or the article is claimed again.
-- +goose Up
GRANT CREATE ON SCHEMA planning TO draqen_definer;
SET LOCAL ROLE draqen_definer;
CREATE OR REPLACE FUNCTION planning.claim_due_kb_publications(p_limit int) RETURNS TABLE (r_workspace uuid, r_id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_limit IS NULL OR p_limit < 1 OR p_limit > 1000 THEN
    RAISE EXCEPTION 'planning.claim_due_kb_publications: invalid limit' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY SELECT a.workspace_id, a.id FROM public.kb_articles a WHERE a.scheduled_publish_at IS NOT NULL AND a.scheduled_publish_at <= now() AND a.deleted_at IS NULL
    ORDER BY a.scheduled_publish_at, a.id LIMIT p_limit;
END
$f$;
REVOKE ALL ON FUNCTION planning.claim_due_kb_publications(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION planning.claim_due_kb_publications(int) TO draqen_system;
COMMENT ON FUNCTION planning.claim_due_kb_publications(int) IS 'Due scheduled publications, any status (F13 R-10). The publish worker must clear scheduled_publish_at when it publishes: the scan no longer filters on status, so an uncleared article is claimed again.';
RESET ROLE;
REVOKE CREATE ON SCHEMA planning FROM draqen_definer;
