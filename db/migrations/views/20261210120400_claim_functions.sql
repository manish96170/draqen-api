-- +module: views
-- +phase: expand
-- Owner: F07 module (views), written by F10 (F10-92, data-model 04 section 19 step 19 and 14.1). planning.claim_due_view_subscriptions(p_limit int): the cross-tenant claim of the
-- scheduler. SECURITY DEFINER, owner draqen_definer, EXECUTE for draqen_system only. It takes the due unpaused subscriptions with FOR UPDATE SKIP LOCKED, pushes their next_check_at
-- five minutes ahead (the lease; the worker writes the real next time after the run) and returns (workspace_id, id) and nothing else; a worker then sets the workspace context for the
-- real work. draqen_definer gets column grants on the table and one SELECT and one UPDATE policy; the UPDATE writes next_check_at only. No dynamic SQL; the argument is the batch size (1 to 1000).
-- The privileges are set before the ownership change (the 20260101000758 pattern); CREATE on schema planning is lent to draqen_definer for it only.
-- Grants: EXECUTE for draqen_system.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS planning;
REVOKE ALL ON SCHEMA planning FROM PUBLIC;
GRANT USAGE ON SCHEMA planning TO draqen_app, draqen_system, draqen_definer;
CREATE POLICY definer_claim_read ON saved_view_subscriptions FOR SELECT TO draqen_definer USING (true);
CREATE POLICY definer_claim_lease ON saved_view_subscriptions FOR UPDATE TO draqen_definer USING (true) WITH CHECK (true);
GRANT SELECT (id, workspace_id, next_check_at, is_paused) ON saved_view_subscriptions TO draqen_definer;
GRANT UPDATE (next_check_at) ON saved_view_subscriptions TO draqen_definer;
CREATE FUNCTION planning.claim_due_view_subscriptions(p_limit int) RETURNS TABLE (r_workspace uuid, r_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_limit IS NULL OR p_limit < 1 OR p_limit > 1000 THEN
    RAISE EXCEPTION 'planning.claim_due_view_subscriptions: invalid limit' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY
    WITH due AS (SELECT s.id FROM public.saved_view_subscriptions s WHERE NOT s.is_paused AND s.next_check_at <= now() ORDER BY s.next_check_at, s.id LIMIT p_limit FOR UPDATE SKIP LOCKED),
    upd AS (UPDATE public.saved_view_subscriptions t SET next_check_at = now() + interval '5 minutes' FROM due WHERE t.id = due.id RETURNING t.workspace_id, t.id)
    SELECT upd.workspace_id, upd.id FROM upd;
END
$f$;
REVOKE ALL ON FUNCTION planning.claim_due_view_subscriptions(int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION planning.claim_due_view_subscriptions(int) TO draqen_system;
GRANT CREATE ON SCHEMA planning TO draqen_definer;
ALTER FUNCTION planning.claim_due_view_subscriptions(int) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA planning FROM draqen_definer;
