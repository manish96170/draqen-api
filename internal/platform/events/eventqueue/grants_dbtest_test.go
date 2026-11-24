//go:build dbtest

package eventqueue_test

// prelude is what no merged migration provides: the DEC-1 roles and app.set_context (identity migration) with the tables its callers read.
const prelude = `
CREATE ROLE draqen_app LOGIN PASSWORD 'apppw' NOSUPERUSER NOBYPASSRLS;
CREATE ROLE draqen_system LOGIN PASSWORD 'syspw' NOSUPERUSER NOBYPASSRLS NOINHERIT;
CREATE SCHEMA app;
CREATE TABLE ws (id uuid PRIMARY KEY, roles_epoch bigint NOT NULL DEFAULT 1);
CREATE TABLE members (ws uuid, uid uuid, authz_epoch bigint NOT NULL DEFAULT 1, PRIMARY KEY (ws, uid));
CREATE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_mt text, p_at text, p_view uuid DEFAULT NULL, p_admin boolean DEFAULT false) RETURNS TABLE (roles_epoch bigint, authz_epoch bigint)
LANGUAGE plpgsql AS $f$ BEGIN
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true), set_config('app.user_id', coalesce(p_user::text, ''), true),
          set_config('app.member_type', p_mt, true), set_config('app.actor_type', p_at, true);
  RETURN QUERY SELECT 1::bigint, 1::bigint;
END $f$;`

// grants is the STAND-IN for the roles migration (U58) and implements RelayContract and queue.RoleContract. After U58 merges the suite must be
// rerun with this const replaced by the migration (the header of every test names the head it was run on).
const grants = `
GRANT USAGE ON SCHEMA app, ops, audit TO draqen_app;
GRANT USAGE ON SCHEMA ops TO draqen_system;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean), ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb) TO draqen_app;
GRANT INSERT ON change_log TO draqen_app;
GRANT INSERT, SELECT (id, created_at, workspace_id, sync_id, seq, type, ordering_key, topics, relayed_at, attempts, next_attempt_at, envelope) ON outbox TO draqen_app;
GRANT UPDATE (relayed_at, attempts, next_attempt_at) ON outbox TO draqen_app, draqen_system;
GRANT SELECT (id, created_at, workspace_id, sync_id, seq, type, ordering_key, topics, relayed_at, attempts, next_attempt_at) ON outbox TO draqen_system;
GRANT INSERT (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) ON outbox TO draqen_system;
CREATE POLICY system_sel ON outbox FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_upd ON outbox FOR UPDATE TO draqen_system USING (workspace_id IS NULL) WITH CHECK (workspace_id IS NULL);
CREATE POLICY system_ins ON outbox FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL);
GRANT SELECT, INSERT, UPDATE ON outbox_relay_state TO draqen_system;
GRANT SELECT, INSERT ON consumer_inbox TO draqen_app, draqen_system;
CREATE POLICY system_sel ON consumer_inbox FOR SELECT TO draqen_system USING (workspace_id IS NULL);
CREATE POLICY system_ins ON consumer_inbox FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL);
CREATE FUNCTION ops.system_outbox_envelope(p_id uuid, p_at timestamptz) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp
  AS $f$ SELECT envelope FROM public.outbox WHERE id = p_id AND created_at = p_at AND workspace_id IS NULL $f$;
REVOKE ALL ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.system_outbox_envelope(uuid, timestamptz) TO draqen_system;
GRANT SELECT, INSERT ON jobs TO draqen_app;
GRANT UPDATE (state, run_at, attempts, locked_by, locked_until, heartbeat_at, started_at, finished_at, last_error) ON jobs TO draqen_app, draqen_system;
GRANT SELECT ON job_kinds TO draqen_app, draqen_system;
GRANT SELECT (id, workspace_id, queue, kind, group_key, priority, state, run_at, attempts, max_attempts, backoff_s, locked_by, locked_until, started_at,
  idempotency_key, chain_id, chain_depth, request_id, requested_by_id) ON jobs TO draqen_system;
GRANT INSERT ON jobs TO draqen_system;
CREATE POLICY system_jobs ON jobs TO draqen_system USING (true) WITH CHECK (true);
CREATE FUNCTION ops.system_job_payload(p_id uuid, p_token text) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public
  AS $f$ SELECT payload FROM jobs WHERE id = p_id AND locked_by = p_token AND state = 'running' AND workspace_id IS NULL $f$;
REVOKE ALL ON FUNCTION ops.system_job_payload(uuid, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.system_job_payload(uuid, text) TO draqen_system;`
