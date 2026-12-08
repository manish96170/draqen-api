-- +module: platform
-- +phase: expand
-- Owner: F00 (U120, B54-1). The SQS jobs pointer runner: an SQS job message is {"v":1,"job_id":...} and nothing else, so the worker (draqen_system) must turn a job
-- id into a claim without knowing the workspace and without ever reading jobs.payload. ops.claim_job_by_id does exactly that for ONE job:
--  * the same claim as the Postgres claim of U14 (state running, attempts + 1, a fresh per-claim token in locked_by, lease in locked_until, heartbeat_at,
--    started_at), so the fenced finish, the heartbeat extension, the release and the reaper of U14 apply to it unchanged;
--  * the row is found by id only and locked (FOR UPDATE SKIP LOCKED); the workspace of the claim is the workspace OF THE ROW, returned to the caller, which
--    runs every later statement under that workspace. The message carries no tenant and the function takes none;
--  * a job that is unknown, canceled, finished, held under a live lease, not yet due, in a blocked group, locked by a concurrent transaction or out of
--    attempts is answered with a distinct outcome and nothing is written; the payload is returned only with the outcome 'claimed', to the claimant;
--  * a running row whose lease expired is taken over (a new token, one more attempt) unless its attempts are used up: that row is left to the reaper, which
--    moves it to dead with its events;
--  * group serialisation is the one of the Postgres claim (same advisory lock key, same gate).
-- draqen_system still has no SELECT on jobs.payload: it reaches the payload of one claimed row only through this function (and ops.system_job_payload for an
-- instance job). The definer role gets the narrow column grants and the two policies this needs; the policies belong to draqen_definer only. The caller's
-- time and lease end are arguments, as for the Postgres claim (the worker clock decides expiry); the lease end is bounded to one hour past the given time.
-- The privileges are set before the ownership change: the migration role may not GRANT or REVOKE on a function after it is owned by draqen_definer.
-- +goose Up
-- RULE for definer-owned functions: draqen_definer is an OR of every policy granted to it, so the read policy below lets ANY definer function see ALL jobs (payload
-- included) whatever its own WHERE says. A definer function that reads jobs must therefore filter by workspace itself (workspace_id IS NULL or the
-- context workspace) or address one row by id as this function does; tests/roles (TestDefinerFunctionsReadingJobsPayloadFilterThemselves) scans every
-- migration for it. The policies are not narrowed with a setting because migrationlint confines set_config to app.set_context.
CREATE POLICY definer_claim_by_id_read ON jobs FOR SELECT TO draqen_definer USING (true);
CREATE POLICY definer_claim_by_id_write ON jobs FOR UPDATE TO draqen_definer USING (state IN ('queued', 'running')) WITH CHECK (state = 'running');
GRANT SELECT (queue, kind, group_key, run_at, attempts, max_attempts, backoff_s, locked_until, started_at, idempotency_key, chain_id, chain_depth, request_id, requested_by_id) ON jobs TO draqen_definer;
GRANT UPDATE (state, attempts, locked_by, locked_until, heartbeat_at, started_at) ON jobs TO draqen_definer;

CREATE FUNCTION ops.claim_job_by_id(p_id uuid, p_worker text, p_now timestamptz, p_until timestamptz)
RETURNS TABLE (r_outcome text, r_token text, r_workspace uuid, r_queue text, r_kind text, r_group text, r_dedupe text, r_attempts int, r_max int, r_backoff int,
  r_request text, r_chain uuid, r_depth smallint, r_by uuid, r_prev_start timestamptz, r_payload jsonb)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
DECLARE
  j record;
  v_state text;
BEGIN
  IF p_id IS NULL OR p_worker IS NULL OR p_worker = '' OR char_length(p_worker) > 64 OR p_now IS NULL OR p_until IS NULL OR p_until <= p_now OR p_until > p_now + interval '1 hour' THEN
    RAISE EXCEPTION 'ops.claim_job_by_id: invalid argument' USING ERRCODE = '22023';
  END IF;
  SELECT x.state, x.workspace_id, x.queue, x.group_key, x.run_at, x.attempts, x.max_attempts, x.locked_until, x.started_at INTO j
    FROM public.jobs x WHERE x.id = p_id FOR UPDATE SKIP LOCKED;
  IF NOT FOUND THEN
    -- not locked: no such row, a row the UPDATE policy hides (a canceled or finished job), or a row another transaction holds
    SELECT x.state INTO v_state FROM public.jobs x WHERE x.id = p_id;
    r_outcome := CASE WHEN NOT FOUND THEN 'unknown' WHEN v_state = 'canceled' THEN 'cancelled' WHEN v_state IN ('succeeded', 'failed', 'dead') THEN 'finished' ELSE 'busy' END;
    RETURN NEXT; RETURN;
  END IF;
  r_outcome := CASE
    WHEN j.state NOT IN ('queued', 'running') THEN 'finished' -- unreachable while the UPDATE policy hides such rows (answered above), kept as the second guard
    WHEN j.state = 'running' AND j.locked_until >= p_now THEN 'leased'
    WHEN j.state = 'running' AND j.attempts >= j.max_attempts THEN 'exhausted'
    WHEN j.state = 'queued' AND j.run_at > p_now THEN 'not_due'
  END;
  IF r_outcome IS NULL AND j.group_key IS NOT NULL THEN
    PERFORM pg_advisory_xact_lock(hashtextextended(length(j.queue)::text || ':' || j.queue || ':' || coalesce('w' || j.workspace_id::text, 'n') || ':'
      || length(j.group_key)::text || ':' || j.group_key, 0));
    IF EXISTS (SELECT 1 FROM public.jobs g WHERE g.queue = j.queue AND g.group_key = j.group_key AND g.workspace_id IS NOT DISTINCT FROM j.workspace_id AND g.id <> p_id
        AND (g.state = 'running' OR (j.state = 'queued' AND g.state = 'queued' AND g.id < p_id))) THEN
      r_outcome := 'group_blocked';
    END IF;
  END IF;
  IF r_outcome IS NOT NULL THEN
    RETURN NEXT; RETURN;
  END IF;
  UPDATE public.jobs u SET state = 'running', attempts = u.attempts + 1, locked_by = p_worker || ':' || gen_random_uuid()::text, locked_until = p_until,
      heartbeat_at = p_now, started_at = coalesce(u.started_at, p_now)
    WHERE u.id = p_id
    RETURNING u.locked_by, u.workspace_id, u.queue, u.kind, u.group_key, u.idempotency_key, u.attempts, u.max_attempts, u.backoff_s, u.request_id, u.chain_id,
      u.chain_depth, u.requested_by_id, u.payload
    INTO r_token, r_workspace, r_queue, r_kind, r_group, r_dedupe, r_attempts, r_max, r_backoff, r_request, r_chain, r_depth, r_by, r_payload;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'ops.claim_job_by_id: the claim was not written' USING ERRCODE = '42501';
  END IF;
  r_outcome := 'claimed';
  r_prev_start := j.started_at;
  RETURN NEXT;
END
$f$;

REVOKE ALL ON FUNCTION ops.claim_job_by_id(uuid, text, timestamptz, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.claim_job_by_id(uuid, text, timestamptz, timestamptz) TO draqen_system;

GRANT CREATE ON SCHEMA ops TO draqen_definer;
ALTER FUNCTION ops.claim_job_by_id(uuid, text, timestamptz, timestamptz) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA ops FROM draqen_definer;

SELECT ops.check_roles(true);
