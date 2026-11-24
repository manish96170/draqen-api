-- +module: platform
-- +phase: expand
-- Owner: F00 (U58, DEC-1, data-model/01 4.5 and 3.0.3). Grants, system-role policies, the app.set_context function and the definer inventory.
-- The roles themselves are cluster objects: deploy/sql/draqen_roles.sql creates them (idempotent, run by the privileged bootstrap role, not by
-- the migration role, because a managed Postgres may refuse CREATE ROLE here and migrationlint refuses DO blocks). This file only needs them
-- to exist; ops.check_roles() fails the migration with a clear message when one is missing or has the wrong shape. The migration role must be
-- able to SET ROLE draqen_definer (the script grants it to draqen_migrate; a managed project grants it to its owner role).
-- Grant policy: every grant is explicit and lives in the migration that creates the object (no ALTER DEFAULT PRIVILEGES; every later
-- migration that creates a table or function carries its own grant block). Partitions are granted exactly like their parent.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS app;

CREATE OR REPLACE FUNCTION ops.check_roles() RETURNS void LANGUAGE plpgsql STABLE SET search_path = pg_catalog AS $f$
DECLARE
  v_all text[] := ARRAY['draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_definer',
    'draqen_bulk_import', 'draqen_security_assign', 'draqen_security_override', 'draqen_support_access'];
  v_missing text;
  v_bad text;
BEGIN
  SELECT string_agg(n, ', ') INTO v_missing FROM unnest(v_all) AS n WHERE NOT EXISTS (SELECT 1 FROM pg_roles r WHERE r.rolname = n);
  IF v_missing IS NOT NULL THEN
    RAISE EXCEPTION 'ops.check_roles: missing roles: %; run deploy/sql/draqen_roles.sql with a role that may manage roles first', v_missing USING ERRCODE = '42704';
  END IF;
  SELECT string_agg(r.rolname, ', ') INTO v_bad FROM pg_roles r WHERE r.rolname = ANY (v_all)
    AND (r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication
      OR (r.rolname IN ('draqen_definer', 'draqen_bulk_import', 'draqen_security_assign', 'draqen_security_override', 'draqen_support_access') AND r.rolcanlogin)
      OR (r.rolname IN ('draqen_worker', 'draqen_system') AND r.rolinherit)
      OR (r.rolname IN ('draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting') AND NOT r.rolcanlogin));
  IF v_bad IS NOT NULL THEN
    RAISE EXCEPTION 'ops.check_roles: roles with the wrong attributes: %', v_bad USING ERRCODE = '42501';
  END IF;
  IF pg_has_role('draqen_system', 'draqen_app', 'MEMBER') OR pg_has_role('draqen_app', 'draqen_system', 'MEMBER') OR pg_has_role('draqen_app', 'draqen_definer', 'MEMBER') THEN
    RAISE EXCEPTION 'ops.check_roles: draqen_system, draqen_app and draqen_definer must not be members of each other' USING ERRCODE = '42501';
  END IF;
  IF NOT pg_has_role(current_user, 'draqen_definer', 'SET') THEN
    RAISE EXCEPTION 'ops.check_roles: the migration role cannot SET ROLE draqen_definer (grant it in the roles script)' USING ERRCODE = '42501';
  END IF;
END
$f$;
REVOKE ALL ON FUNCTION ops.check_roles() FROM PUBLIC;
SELECT ops.check_roles();

-- app.set_context: first statement of every tenant transaction. Validates the arguments, sets the GUCs transaction-locally and returns the epoch pair.
-- The epochs are the constant pair (1, 1) until F00-U66 (0009 authz epochs) replaces this body with reads of workspaces.roles_epoch and
-- workspace_members.authz_epoch; no identity table exists yet, so there is nothing to revoke before then.
CREATE OR REPLACE FUNCTION app.set_context(p_ws uuid, p_user uuid, p_member_type text, p_actor_type text, p_view_as uuid DEFAULT NULL, p_is_admin boolean DEFAULT false)
RETURNS TABLE (roles_epoch bigint, authz_epoch bigint) LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog AS $f$
BEGIN
  IF p_ws = '00000000-0000-0000-0000-000000000000'::uuid THEN
    RAISE EXCEPTION 'app.set_context: the nil workspace is not a tenant' USING ERRCODE = '22023';
  END IF;
  IF p_member_type IS NULL OR p_member_type NOT IN ('internal', 'customer', 'guest') THEN
    RAISE EXCEPTION 'app.set_context: unknown member type' USING ERRCODE = '22023';
  END IF;
  IF p_actor_type IS NULL OR p_actor_type NOT IN ('user', 'api_key', 'app', 'rule', 'loop', 'integration', 'sync', 'import', 'system', 'share_link') THEN
    RAISE EXCEPTION 'app.set_context: unknown actor type' USING ERRCODE = '22023';
  END IF;
  PERFORM set_config('app.workspace_id', coalesce(p_ws::text, ''), true), set_config('app.user_id', coalesce(p_user::text, ''), true),
    set_config('app.member_type', p_member_type, true), set_config('app.actor_type', p_actor_type, true),
    set_config('app.view_as_session_id', coalesce(p_view_as::text, ''), true), set_config('app.is_admin', CASE WHEN p_is_admin THEN '1' ELSE '' END, true);
  RETURN QUERY SELECT 1::bigint, 1::bigint;
END
$f$;

-- NULL-workspace system job: the payload is readable only through this function (the system role has no SELECT on jobs.payload)
CREATE OR REPLACE FUNCTION ops.system_job_payload(p_id uuid, p_token text) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $f$
  SELECT j.payload FROM public.jobs j WHERE j.id = p_id AND j.locked_by = p_token AND j.state = 'running' AND j.workspace_id IS NULL
$f$;

-- instance defaults of feature flags (workspace_id IS NULL) with tenant precedence, as a barrier view over rows the definer role may read;
-- draqen_app has no privilege on feature_flags itself
CREATE POLICY instance_defaults ON feature_flags FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
CREATE POLICY definer_system_payload ON jobs FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
CREATE VIEW feature_flags_effective WITH (security_barrier = true) AS
  SELECT DISTINCT ON (f.key) f.key, f.is_enabled, f.rollout_percent, f.payload, f.expires_at, f.updated_at, (f.workspace_id IS NULL) AS instance_default
  FROM feature_flags f ORDER BY f.key, f.workspace_id NULLS LAST;
CREATE VIEW instance_config_public AS
  SELECT c.key, c.value, c.description, c.version, c.updated_at FROM instance_config c WHERE c.is_public AND NOT c.is_secret;

-- system-role policies (explicit, TO draqen_system): the only cross-tenant paths, each limited by column grants below
CREATE POLICY system_claim_read ON jobs FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_claim_write ON jobs FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);
CREATE POLICY system_claim_insert ON jobs FOR INSERT TO draqen_system WITH CHECK (true);
CREATE POLICY system_relay_read ON outbox FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_relay_write ON outbox FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);
CREATE POLICY system_inbox_read ON consumer_inbox FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_inbox_insert ON consumer_inbox FOR INSERT TO draqen_system WITH CHECK (true);
CREATE POLICY system_seal_read ON audit_log FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_seal_write ON audit_log FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);
CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (true) WITH CHECK (true);
CREATE POLICY system_buckets ON rate_limit_buckets TO draqen_system USING (true) WITH CHECK (true);

-- definer functions: owner draqen_definer, explicit EXECUTE, nothing for PUBLIC
GRANT CREATE ON SCHEMA ops, audit, app TO draqen_definer;
ALTER FUNCTION ops.next_sync_id(int) OWNER TO draqen_definer;
ALTER FUNCTION audit.write(text, text, text, text, uuid, jsonb) OWNER TO draqen_definer;
ALTER FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) OWNER TO draqen_definer;
ALTER FUNCTION ops.system_job_payload(uuid, text) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA ops, audit, app FROM draqen_definer;
REVOKE ALL ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean), ops.system_job_payload(uuid, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean), ops.next_sync_id(int) TO draqen_app, draqen_worker;
GRANT EXECUTE ON FUNCTION audit.write(text, text, text, text, uuid, jsonb) TO draqen_app;
GRANT EXECUTE ON FUNCTION ops.system_job_payload(uuid, text) TO draqen_system;
GRANT EXECUTE ON FUNCTION audit.check_metadata(jsonb), audit.payload_canonical(public.audit_payloads) TO draqen_definer;
GRANT USAGE ON SCHEMA app, ops, audit TO draqen_definer;
GRANT USAGE ON SCHEMA app, ops TO draqen_app, draqen_worker;
GRANT USAGE ON SCHEMA audit TO draqen_app;
GRANT USAGE ON SCHEMA ops TO draqen_system;
GRANT USAGE ON SCHEMA platform TO draqen_app, draqen_system;

-- what the definer functions touch (RLS applies to the definer role too: its policies are the GUC policy and the two TO draqen_definer ones)
GRANT SELECT, INSERT, UPDATE (last_sync_id, updated_at) ON workspace_sync TO draqen_definer;
GRANT SELECT, INSERT ON audit_log, audit_log_default, audit_log_2026_11, audit_log_2026_12, audit_log_2027_01, audit_log_2027_02, audit_payloads, audit_payloads_default, audit_payloads_2026_11, audit_payloads_2026_12, audit_payloads_2027_01, audit_payloads_2027_02 TO draqen_definer;
GRANT SELECT (id, workspace_id, locked_by, state, payload) ON jobs TO draqen_definer;
GRANT SELECT ON feature_flags TO draqen_definer;

-- draqen_app: tenant tables under RLS
GRANT SELECT ON workspace_sync TO draqen_app;
GRANT INSERT ON outbox, outbox_default, outbox_2026_11_22, outbox_2026_11_23, outbox_2026_11_24, outbox_2026_11_25, outbox_2026_11_26, outbox_2026_11_27, outbox_2026_11_28, outbox_2026_11_29, outbox_2026_11_30, outbox_2026_12_01, outbox_2026_12_02, outbox_2026_12_03, outbox_2026_12_04, outbox_2026_12_05, outbox_2026_12_06, outbox_2026_12_07, outbox_2026_12_08, outbox_2026_12_09, outbox_2026_12_10, outbox_2026_12_11, outbox_2026_12_12, outbox_2026_12_13, outbox_2026_12_14, outbox_2026_12_15, outbox_2026_12_16, outbox_2026_12_17, outbox_2026_12_18, outbox_2026_12_19, outbox_2026_12_20, outbox_2026_12_21, outbox_2026_12_22, outbox_2026_12_23 TO draqen_app;
GRANT SELECT, INSERT ON change_log, change_log_default, change_log_2026_11, change_log_2026_12, change_log_2027_01, change_log_2027_02 TO draqen_app;
GRANT SELECT ON audit_log, audit_log_default, audit_log_2026_11, audit_log_2026_12, audit_log_2027_01, audit_log_2027_02, audit_payloads, audit_payloads_default, audit_payloads_2026_11, audit_payloads_2026_12, audit_payloads_2027_01, audit_payloads_2027_02 TO draqen_app;
GRANT SELECT, INSERT ON jobs TO draqen_app;
GRANT UPDATE (state, run_at, attempts, locked_by, locked_until, heartbeat_at, started_at, finished_at, last_error, result, dispatched_at) ON jobs TO draqen_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON idempotency_keys, usage_counters, api_usage_hourly TO draqen_app;
GRANT SELECT ON job_kinds, plans, feature_registry, plan_entitlements, workspace_plans, workspace_entitlement_overrides, rate_limit_overrides TO draqen_app;
GRANT SELECT ON feature_flags_effective, instance_config_public TO draqen_app;
GRANT SELECT ON platform.app_releases TO draqen_app, draqen_system;

-- draqen_system: column grants, never tenant payloads (jobs.payload and result stay unreadable; RoleContract of queue)
GRANT SELECT (id, workspace_id, queue, kind, group_key, priority, state, run_at, attempts, max_attempts, backoff_s, locked_by, locked_until, started_at,
  idempotency_key, chain_id, chain_depth, request_id, requested_by_id) ON jobs TO draqen_system;
GRANT UPDATE (state, run_at, attempts, locked_by, locked_until, heartbeat_at, started_at, finished_at, last_error) ON jobs TO draqen_system;
GRANT INSERT ON jobs TO draqen_system;
GRANT SELECT ON job_kinds TO draqen_system;
GRANT SELECT (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, payload_ref, idempotency_key,
  relayed_at, attempts, next_attempt_at), UPDATE (relayed_at, attempts, next_attempt_at) ON outbox, outbox_default, outbox_2026_11_22, outbox_2026_11_23, outbox_2026_11_24, outbox_2026_11_25, outbox_2026_11_26, outbox_2026_11_27, outbox_2026_11_28, outbox_2026_11_29, outbox_2026_11_30, outbox_2026_12_01, outbox_2026_12_02, outbox_2026_12_03, outbox_2026_12_04, outbox_2026_12_05, outbox_2026_12_06, outbox_2026_12_07, outbox_2026_12_08, outbox_2026_12_09, outbox_2026_12_10, outbox_2026_12_11, outbox_2026_12_12, outbox_2026_12_13, outbox_2026_12_14, outbox_2026_12_15, outbox_2026_12_16, outbox_2026_12_17, outbox_2026_12_18, outbox_2026_12_19, outbox_2026_12_20, outbox_2026_12_21, outbox_2026_12_22, outbox_2026_12_23 TO draqen_system;
GRANT SELECT, INSERT, UPDATE ON outbox_relay_state TO draqen_system;
GRANT SELECT, INSERT ON consumer_inbox, consumer_inbox_default, consumer_inbox_2026_11_22, consumer_inbox_2026_11_23, consumer_inbox_2026_11_24, consumer_inbox_2026_11_25, consumer_inbox_2026_11_26, consumer_inbox_2026_11_27, consumer_inbox_2026_11_28, consumer_inbox_2026_11_29, consumer_inbox_2026_11_30, consumer_inbox_2026_12_01, consumer_inbox_2026_12_02, consumer_inbox_2026_12_03, consumer_inbox_2026_12_04, consumer_inbox_2026_12_05, consumer_inbox_2026_12_06, consumer_inbox_2026_12_07, consumer_inbox_2026_12_08, consumer_inbox_2026_12_09, consumer_inbox_2026_12_10, consumer_inbox_2026_12_11, consumer_inbox_2026_12_12, consumer_inbox_2026_12_13, consumer_inbox_2026_12_14, consumer_inbox_2026_12_15, consumer_inbox_2026_12_16, consumer_inbox_2026_12_17, consumer_inbox_2026_12_18, consumer_inbox_2026_12_19, consumer_inbox_2026_12_20, consumer_inbox_2026_12_21, consumer_inbox_2026_12_22, consumer_inbox_2026_12_23 TO draqen_system;
GRANT SELECT (id, created_at, workspace_id, workspace_seq, prev_hash, row_hash, sealed_at), UPDATE (workspace_seq, prev_hash, row_hash, sealed_at) ON audit_log, audit_log_default, audit_log_2026_11, audit_log_2026_12, audit_log_2027_01, audit_log_2027_02 TO draqen_system;
GRANT SELECT, INSERT, UPDATE (state, row_estimate, size_bytes, held_rows, archive_s3_key, detached_at, dropped_at) ON partition_registry TO draqen_system;
GRANT SELECT, INSERT, UPDATE (ran_at) ON daily_job_runs TO draqen_system;
GRANT SELECT, INSERT, UPDATE, DELETE ON rate_limit_buckets TO draqen_system;

-- explicit denials: nothing for PUBLIC, and no runtime role reads credentials, instance_config or the registries
REVOKE ALL ON feature_flags_effective, instance_config_public, workspace_sync, outbox_relay_state, partition_registry, job_kinds, jobs FROM PUBLIC;
REVOKE ALL ON SCHEMA app FROM PUBLIC;
