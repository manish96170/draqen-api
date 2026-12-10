-- +module: collab
-- +phase: expand
-- Owner: F12 module (collab), written by F10 (F10-92, data-model 04 section 19 step 19 and 14.1). planning.claim_idle_rooms(p_limit int, p_idle_s int, p_owner text): the cross-tenant claim of
-- idle document rooms for the compactor. SECURITY DEFINER, owner draqen_definer, EXECUTE for draqen_system only. It takes rooms with no connection, idle for p_idle_s seconds or more and
-- not under a live lease, with FOR UPDATE SKIP LOCKED, sets lease_owner to p_owner and lease_until five minutes ahead and returns (workspace_id, document_id) and nothing else. draqen_definer
-- gets column grants and one SELECT and one UPDATE policy; the UPDATE writes lease_owner and lease_until only. No dynamic SQL. Arguments: batch size 1 to 1000, idle seconds 1 to 86400,
-- owner 1 to 64 characters. CREATE on schema planning is lent to draqen_definer for the ownership change. Grants: EXECUTE for draqen_system.
-- +goose Up
CREATE POLICY definer_claim_read ON doc_rooms FOR SELECT TO draqen_definer USING (true);
CREATE POLICY definer_claim_lease ON doc_rooms FOR UPDATE TO draqen_definer USING (true) WITH CHECK (true);
GRANT SELECT (document_id, workspace_id, state, connection_count, last_activity_at, lease_until) ON doc_rooms TO draqen_definer;
GRANT UPDATE (lease_owner, lease_until) ON doc_rooms TO draqen_definer;
CREATE FUNCTION planning.claim_idle_rooms(p_limit int, p_idle_s int, p_owner text) RETURNS TABLE (r_workspace uuid, r_document uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_limit IS NULL OR p_limit < 1 OR p_limit > 1000 OR p_idle_s IS NULL OR p_idle_s < 1 OR p_idle_s > 86400 OR p_owner IS NULL OR char_length(p_owner) NOT BETWEEN 1 AND 64 THEN
    RAISE EXCEPTION 'planning.claim_idle_rooms: invalid argument' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY
    WITH due AS (SELECT r.document_id FROM public.doc_rooms r WHERE r.connection_count = 0 AND r.state IN ('open', 'idle') AND r.last_activity_at <= now() - make_interval(secs => p_idle_s)
        AND (r.lease_until IS NULL OR r.lease_until <= now()) ORDER BY r.last_activity_at, r.document_id LIMIT p_limit FOR UPDATE SKIP LOCKED),
    upd AS (UPDATE public.doc_rooms t SET lease_owner = p_owner, lease_until = now() + interval '5 minutes' FROM due WHERE t.document_id = due.document_id RETURNING t.workspace_id, t.document_id)
    SELECT upd.workspace_id, upd.document_id FROM upd;
END
$f$;
REVOKE ALL ON FUNCTION planning.claim_idle_rooms(int, int, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION planning.claim_idle_rooms(int, int, text) TO draqen_system;
GRANT CREATE ON SCHEMA planning TO draqen_definer;
ALTER FUNCTION planning.claim_idle_rooms(int, int, text) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA planning FROM draqen_definer;
