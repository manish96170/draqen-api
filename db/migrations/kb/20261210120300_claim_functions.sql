-- +module: kb
-- +phase: expand
-- Owner: F13 module (kb), written by F10 (F10-92, data-model 04 section 19 step 19 and 14.1). planning.claim_due_kb_publications(p_limit int): the cross-tenant scan of articles whose
-- scheduled publication time has come. SECURITY DEFINER, owner draqen_definer, EXECUTE for draqen_system only. Returns (workspace_id, id) and nothing else, oldest first. kb_articles has no
-- lease column, so there is no claim write: the worker's publish is idempotent (the article leaves the scan once it is published). draqen_definer gets column SELECT and one SELECT policy;
-- it never writes. No dynamic SQL; the argument is the batch size (1 to 1000). CREATE on schema planning is lent to draqen_definer for the ownership change. Grants: EXECUTE for draqen_system.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS planning;
REVOKE ALL ON SCHEMA planning FROM PUBLIC;
GRANT USAGE ON SCHEMA planning TO draqen_app, draqen_system, draqen_definer;
CREATE POLICY definer_claim_read ON kb_articles FOR SELECT TO draqen_definer USING (true);
GRANT SELECT (id, workspace_id, status, scheduled_publish_at, deleted_at) ON kb_articles TO draqen_definer;
CREATE FUNCTION planning.claim_due_kb_publications(p_limit int) RETURNS TABLE (r_workspace uuid, r_id uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_limit IS NULL OR p_limit < 1 OR p_limit > 1000 THEN
    RAISE EXCEPTION 'planning.claim_due_kb_publications: invalid limit' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY SELECT a.workspace_id, a.id FROM public.kb_articles a WHERE a.scheduled_publish_at IS NOT NULL AND a.scheduled_publish_at <= now() AND a.status <> 'published' AND a.deleted_at IS NULL
    ORDER BY a.scheduled_publish_at, a.id LIMIT p_limit;
END
$f$;
REVOKE ALL ON FUNCTION planning.claim_due_kb_publications(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION planning.claim_due_kb_publications(int) TO draqen_system;
GRANT CREATE ON SCHEMA planning TO draqen_definer;
ALTER FUNCTION planning.claim_due_kb_publications(int) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA planning FROM draqen_definer;
