-- +module: sla
-- +phase: expand
-- Owner: F15 module (sla), written by F14 (F14-44, data-model 05 section 13 step 11 and 7.6)
-- sla.claim_due_sla(p_limit int): the cross-tenant claim of the SLA scheduler tick. SECURITY DEFINER, owner draqen_definer, EXECUTE for draqen_system only. It takes the running timers whose
-- next_check_at has come with FOR UPDATE SKIP LOCKED, pushes their next_check_at five minutes ahead (the lease; the engine writes the real next check after the run) and returns
-- (workspace_id, id) and nothing else. draqen_definer gets column grants on issue_sla and one SELECT and one UPDATE policy; the UPDATE writes next_check_at only. No dynamic SQL; the argument
-- is the batch size (1 to 1000). CREATE on schema sla is lent to draqen_definer for the ownership change only. Grants: EXECUTE for draqen_system.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS sla;
REVOKE ALL ON SCHEMA sla FROM PUBLIC;
GRANT USAGE ON SCHEMA sla TO draqen_app, draqen_system, draqen_definer;
CREATE POLICY definer_claim_read ON issue_sla FOR SELECT TO draqen_definer USING (true);
CREATE POLICY definer_claim_lease ON issue_sla FOR UPDATE TO draqen_definer USING (true) WITH CHECK (true);
GRANT SELECT (id, workspace_id, next_check_at, state) ON issue_sla TO draqen_definer;
GRANT UPDATE (next_check_at) ON issue_sla TO draqen_definer;
CREATE FUNCTION sla.claim_due_sla(p_limit int) RETURNS TABLE (r_workspace uuid, r_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_limit IS NULL OR p_limit < 1 OR p_limit > 1000 THEN
    RAISE EXCEPTION 'sla.claim_due_sla: invalid limit' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY
    WITH due AS (SELECT s.id FROM public.issue_sla s WHERE s.state = 'running' AND s.next_check_at IS NOT NULL AND s.next_check_at <= now() ORDER BY s.next_check_at, s.id LIMIT p_limit FOR UPDATE SKIP LOCKED),
    upd AS (UPDATE public.issue_sla t SET next_check_at = now() + interval '5 minutes' FROM due WHERE t.id = due.id RETURNING t.workspace_id, t.id)
    SELECT upd.workspace_id, upd.id FROM upd;
END
$f$;
REVOKE ALL ON FUNCTION sla.claim_due_sla(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION sla.claim_due_sla(int) TO draqen_system;
GRANT CREATE ON SCHEMA sla TO draqen_definer;
ALTER FUNCTION sla.claim_due_sla(int) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA sla FROM draqen_definer;
