-- +module: dashboards
-- +phase: expand
-- Owner: F23 module (dashboards), written by F10 (F10-92, data-model 04 section 19 step 19 and 14.1). planning.claim_due_schedules(p_limit int): the cross-tenant claim of due report
-- schedules. SECURITY DEFINER, owner draqen_definer, EXECUTE for draqen_system only. It takes the due enabled, not deleted schedules with FOR UPDATE SKIP LOCKED, pushes next_run_at five
-- minutes ahead (the lease; the worker writes the real next time after the run) and returns (workspace_id, id) and nothing else. draqen_definer gets column grants and one SELECT and one
-- UPDATE policy; the UPDATE writes next_run_at only. No dynamic SQL; the argument is the batch size (1 to 1000). CREATE on schema planning is lent to draqen_definer for the ownership change.
-- Grants: EXECUTE for draqen_system.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS planning;
REVOKE ALL ON SCHEMA planning FROM PUBLIC;
GRANT USAGE ON SCHEMA planning TO draqen_app, draqen_system, draqen_definer;
CREATE POLICY definer_claim_read ON dashboard_schedules FOR SELECT TO draqen_definer USING (true);
CREATE POLICY definer_claim_lease ON dashboard_schedules FOR UPDATE TO draqen_definer USING (true) WITH CHECK (true);
GRANT SELECT (id, workspace_id, next_run_at, is_enabled, deleted_at) ON dashboard_schedules TO draqen_definer;
GRANT UPDATE (next_run_at) ON dashboard_schedules TO draqen_definer;
CREATE FUNCTION planning.claim_due_schedules(p_limit int) RETURNS TABLE (r_workspace uuid, r_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_limit IS NULL OR p_limit < 1 OR p_limit > 1000 THEN
    RAISE EXCEPTION 'planning.claim_due_schedules: invalid limit' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY
    WITH due AS (SELECT s.id FROM public.dashboard_schedules s WHERE s.is_enabled AND s.deleted_at IS NULL AND s.next_run_at <= now() ORDER BY s.next_run_at, s.id LIMIT p_limit FOR UPDATE SKIP LOCKED),
    upd AS (UPDATE public.dashboard_schedules t SET next_run_at = now() + interval '5 minutes' FROM due WHERE t.id = due.id RETURNING t.workspace_id, t.id)
    SELECT upd.workspace_id, upd.id FROM upd;
END
$f$;
REVOKE ALL ON FUNCTION planning.claim_due_schedules(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION planning.claim_due_schedules(int) TO draqen_system;
GRANT CREATE ON SCHEMA planning TO draqen_definer;
ALTER FUNCTION planning.claim_due_schedules(int) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA planning FROM draqen_definer;
