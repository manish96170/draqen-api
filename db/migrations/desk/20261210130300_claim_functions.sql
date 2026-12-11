-- +module: desk
-- +phase: expand
-- Owner: F16 module (desk) (F14-44, data-model 05 section 13 step 11 and 7.6)
-- desk.claim_due_csat(p_limit int) and desk.resolve_csat_token(p_token_hash bytea): the cross-tenant claim of the CSAT sender and the pre-tenant resolver of the survey link. SECURITY DEFINER, owner
-- draqen_definer, EXECUTE for draqen_system only. claim_due_csat takes the scheduled surveys whose scheduled_at has come and whose lease is free with FOR UPDATE SKIP LOCKED, sets lease_until five minutes ahead and
-- returns (workspace_id, id) only; resolve_csat_token returns (workspace_id, survey_id) of the survey with that token hash (the caller validates expiry and state in a tenant transaction). draqen_definer
-- gets column grants and one SELECT policy; the UPDATE policy writes lease_until only. No dynamic SQL; the claim argument is the batch size (1 to 1000). CREATE on schema desk is lent to draqen_definer
-- for the ownership change only. Grants: EXECUTE for draqen_system.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS desk;
REVOKE ALL ON SCHEMA desk FROM PUBLIC;
GRANT USAGE ON SCHEMA desk TO draqen_app, draqen_system, draqen_definer;
CREATE POLICY definer_claim_read ON csat_surveys FOR SELECT TO draqen_definer USING (true);
CREATE POLICY definer_claim_lease ON csat_surveys FOR UPDATE TO draqen_definer USING (true) WITH CHECK (true);
GRANT SELECT (id, workspace_id, state, scheduled_at, lease_until, token_hash) ON csat_surveys TO draqen_definer;
GRANT UPDATE (lease_until) ON csat_surveys TO draqen_definer;
CREATE FUNCTION desk.claim_due_csat(p_limit int) RETURNS TABLE (r_workspace uuid, r_id uuid)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  IF p_limit IS NULL OR p_limit < 1 OR p_limit > 1000 THEN
    RAISE EXCEPTION 'desk.claim_due_csat: invalid limit' USING ERRCODE = '22023';
  END IF;
  RETURN QUERY
    WITH due AS (SELECT s.id FROM public.csat_surveys s WHERE s.state = 'scheduled' AND s.scheduled_at <= now() AND (s.lease_until IS NULL OR s.lease_until <= now()) ORDER BY s.scheduled_at, s.id LIMIT p_limit FOR UPDATE SKIP LOCKED),
    upd AS (UPDATE public.csat_surveys t SET lease_until = now() + interval '5 minutes' FROM due WHERE t.id = due.id RETURNING t.workspace_id, t.id)
    SELECT upd.workspace_id, upd.id FROM upd;
END
$f$;
CREATE FUNCTION desk.resolve_csat_token(p_token_hash bytea) RETURNS TABLE (r_workspace uuid, r_survey uuid)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
BEGIN
  RETURN QUERY SELECT s.workspace_id, s.id FROM public.csat_surveys s WHERE s.token_hash = p_token_hash LIMIT 1;
END
$f$;
REVOKE ALL ON FUNCTION desk.claim_due_csat(int) FROM PUBLIC;
REVOKE ALL ON FUNCTION desk.resolve_csat_token(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION desk.claim_due_csat(int) TO draqen_system;
GRANT EXECUTE ON FUNCTION desk.resolve_csat_token(bytea) TO draqen_system;
GRANT CREATE ON SCHEMA desk TO draqen_definer;
ALTER FUNCTION desk.claim_due_csat(int) OWNER TO draqen_definer;
ALTER FUNCTION desk.resolve_csat_token(bytea) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA desk FROM draqen_definer;
