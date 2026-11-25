-- +module: platform
-- +phase: expand
-- Owner: F00 (U58, DEC-1, data-model/01 4.5 and 3.0.3). Grants, system-role policies, the app.set_context function and the definer inventory.
-- The roles themselves are cluster objects: deploy/sql/draqen_roles.sql creates them (idempotent, run by the privileged bootstrap role, not by
-- the migration role, because a managed Postgres may refuse CREATE ROLE here and migrationlint refuses DO blocks). This file only needs them
-- to exist; ops.check_roles() fails the migration with a clear message when one is missing, has the wrong shape, has any membership outside
-- the DEC-1 edge set (recursively, with exact SET/INHERIT/ADMIN options), or when schema, database, default-privilege or ownership state is unsafe.
-- The migration role must be a member of draqen_definer WITH SET TRUE, INHERIT FALSE, ADMIN FALSE: the script grants it to draqen_migrate or
-- draqen_owner; another owner name is declared with ALTER DATABASE ... SET draqen.migration_roles and one GRANT (the failure message prints both).
-- The role graph is audited by ops.role_report here (start and end) and at every process start (db.AssertRoleGraph): a no-op run executes no SQL.
-- Grant policy: every grant is explicit and lives in the migration that creates the object (no ALTER DEFAULT PRIVILEGES; every later
-- migration that creates a table or function carries its own grant block). Partitions are granted exactly like their parent.
-- +goose Up
CREATE SCHEMA IF NOT EXISTS app;

-- PG16 is the floor (pg_auth_members.set_option and inherit_option). The public schema is hardened first so the check below can verify it.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;

-- ops.role_report is the one catalogue audit of the role graph. It returns '' when clean, else the violations joined by '; ' (a missing role starts the text
-- with 'missing roles:'). It is read-only and runs in three places: ops.check_roles at the start of this migration (p_final false: the definer functions are
-- not yet transferred), ops.check_roles(true) at its end, and on EVERY process start through db.AssertRoleGraph (a no-op migration run executes no SQL,
-- so the migration alone can never be the only guard). Approved migration principals: draqen_migrate, draqen_owner and the comma list in the
-- database-level setting draqen.migration_roles (ALTER DATABASE ... SET, which a session cannot override). An approved principal may hold SET-only
-- membership of draqen_definer and, as the creator of the roles, the ADMIN-only edges PostgreSQL 16 grants a CREATEROLE role; nobody else may hold any edge.
CREATE OR REPLACE FUNCTION ops.role_report(p_final boolean DEFAULT false) RETURNS text LANGUAGE plpgsql STABLE SET search_path = pg_catalog AS $f$
DECLARE
  v_all text[] := ARRAY['draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting', 'draqen_definer',
    'draqen_bulk_import', 'draqen_security_assign', 'draqen_security_override', 'draqen_support_access'];
  v_runtime text[] := ARRAY['draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting'];
  v_mig text[];
  v_msgs text[] := '{}';
  v_bad text;
BEGIN
  SELECT string_agg(n, ', ') INTO v_bad FROM unnest(v_all) AS n WHERE NOT EXISTS (SELECT 1 FROM pg_roles r WHERE r.rolname = n);
  IF v_bad IS NOT NULL THEN
    RETURN 'missing roles: ' || v_bad;
  END IF;
  SELECT ARRAY['draqen_migrate', 'draqen_owner'] || coalesce((SELECT string_to_array(replace(string_agg(substr(c, 24), ','), ' ', ''), ',')
    FROM pg_db_role_setting s, unnest(s.setconfig) AS c WHERE s.setrole = 0 AND s.setdatabase = (SELECT oid FROM pg_database WHERE datname = current_database())
      AND c LIKE 'draqen.migration_roles=%'), '{}') INTO v_mig;
  SELECT string_agg(r.rolname, ', ') INTO v_bad FROM pg_roles r WHERE r.rolname = ANY (v_all)
    AND (r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication
      OR (r.rolname IN ('draqen_definer', 'draqen_bulk_import', 'draqen_security_assign', 'draqen_security_override', 'draqen_support_access') AND r.rolcanlogin)
      OR (r.rolname IN ('draqen_worker', 'draqen_system') AND r.rolinherit)
      OR (r.rolname IN ('draqen_app', 'draqen_worker', 'draqen_system', 'draqen_authn', 'draqen_public', 'draqen_reporting') AND NOT r.rolcanlogin));
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('roles with the wrong attributes: ' || v_bad);
  END IF;
  SELECT string_agg(g.rolname || ' -> ' || u.rolname, ', ') INTO v_bad
    FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member
    WHERE (g.rolname = ANY (v_all) OR u.rolname = ANY (v_all))
      AND NOT (
        ((m.set_option AND NOT m.inherit_option AND NOT m.admin_option) AND (
          (g.rolname, u.rolname) IN (('draqen_app', 'draqen_worker'), ('draqen_bulk_import', 'draqen_worker'), ('draqen_security_override', 'draqen_worker'),
            ('draqen_support_access', 'draqen_worker'), ('draqen_security_assign', 'draqen_app'))
          OR (g.rolname = 'draqen_definer' AND u.rolname = ANY (v_mig))))
        OR (m.admin_option AND NOT m.set_option AND NOT m.inherit_option AND g.rolname = ANY (v_all) AND u.rolname = ANY (v_mig) AND NOT u.rolsuper));
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('unexpected role memberships or membership options (granted role -> member; approved migration principals are draqen_migrate, draqen_owner and the database setting draqen.migration_roles): ' || v_bad);
  END IF;
  SELECT string_agg(r || ' is a member of ' || x.rolname, ', ') INTO v_bad FROM unnest(v_all) AS r, pg_roles x WHERE x.rolname <> ALL (v_all) AND pg_has_role(r::name, x.oid, 'MEMBER');
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('roles reach privileges outside the draqen set: ' || v_bad);
  END IF;
  SELECT string_agg(r.rolname || ' ' || c, ', ') INTO v_bad FROM pg_db_role_setting s JOIN pg_roles r ON r.oid = s.setrole, unnest(s.setconfig) AS c
    WHERE r.rolname = ANY (v_all) AND split_part(c, '=', 1) IN ('role', 'session_authorization', 'row_security');
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('role-level settings that switch role or row security: ' || v_bad);
  END IF;
  SELECT string_agg(n.nspname || ' (' || r || ')', ', ') INTO v_bad FROM pg_namespace n, unnest(v_runtime) AS r
    WHERE n.nspname IN ('public', 'platform', 'app', 'ops', 'audit') AND has_schema_privilege(r::name, n.oid, 'CREATE');
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('CREATE on a schema for a runtime role or PUBLIC: ' || v_bad);
  END IF;
  SELECT string_agg(r, ', ') INTO v_bad FROM unnest(v_all) AS r WHERE has_database_privilege(r::name, current_database(), 'CREATE');
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('CREATE on the database for: ' || v_bad);
  END IF;
  SELECT string_agg(d.defaclnamespace::regnamespace::text || ' ' || d.defaclobjtype::text, ', ') INTO v_bad
    FROM pg_default_acl d, aclexplode(d.defaclacl) AS a
    WHERE (a.grantee = 0 OR a.grantee IN (SELECT oid FROM pg_roles WHERE rolname = ANY (v_all))) AND d.defaclrole NOT IN (SELECT oid FROM pg_roles WHERE rolname = ANY (v_runtime));
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('default privileges granting to PUBLIC or a draqen role: ' || v_bad);
  END IF;
  SELECT string_agg(o, ', ') INTO v_bad FROM (
    SELECT 'relation ' || c.oid::regclass::text AS o FROM pg_class c JOIN pg_roles r ON r.oid = c.relowner
      WHERE r.rolname = ANY (v_all) AND NOT (r.rolname = 'draqen_definer' AND c.relkind = 'v')
    UNION ALL SELECT 'function ' || p.oid::regprocedure::text FROM pg_proc p JOIN pg_roles r ON r.oid = p.proowner WHERE r.rolname = ANY (v_runtime)
    UNION ALL SELECT 'schema ' || n.nspname FROM pg_namespace n JOIN pg_roles r ON r.oid = n.nspowner WHERE r.rolname = ANY (v_all)
    UNION ALL SELECT 'database ' || d.datname FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba WHERE r.rolname = ANY (v_all)) AS x;
  IF v_bad IS NOT NULL THEN
    v_msgs := v_msgs || ('draqen roles own objects they must not own: ' || v_bad);
  END IF;
  IF p_final THEN
    SELECT string_agg(p.oid::regprocedure::text, ', ') INTO v_bad FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
      WHERE p.prosecdef AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND (
        p.proowner <> 'draqen_definer'::regrole OR p.proacl IS NULL
        OR NOT EXISTS (SELECT 1 FROM unnest(coalesce(p.proconfig, '{}')) AS c WHERE c LIKE 'search_path=%')
        OR EXISTS (SELECT 1 FROM aclexplode(p.proacl) AS x WHERE x.grantee = 0));
    IF v_bad IS NOT NULL THEN
      v_msgs := v_msgs || ('SECURITY DEFINER functions not owned by draqen_definer, without a pinned search_path or executable by PUBLIC: ' || v_bad);
    END IF;
    SELECT string_agg(c.relname, ', ') INTO v_bad FROM pg_class c WHERE c.relname IN ('feature_flags_effective', 'instance_config_public')
      AND c.relnamespace = 'public'::regnamespace AND c.relowner <> 'draqen_definer'::regrole;
    IF v_bad IS NOT NULL THEN
      v_msgs := v_msgs || ('views not owned by draqen_definer: ' || v_bad);
    END IF;
  END IF;
  RETURN array_to_string(v_msgs, '; ');
END
$f$;

CREATE OR REPLACE FUNCTION ops.check_roles(p_final boolean DEFAULT false) RETURNS void LANGUAGE plpgsql STABLE SET search_path = pg_catalog AS $f$
DECLARE
  v_report text := ops.role_report(p_final);
BEGIN
  IF v_report LIKE 'missing roles:%' THEN
    RAISE EXCEPTION 'ops.check_roles: %; run deploy/sql/draqen_roles.sql with a role that may manage roles first', v_report USING ERRCODE = '42704';
  END IF;
  IF v_report <> '' THEN
    RAISE EXCEPTION 'ops.check_roles: %', v_report USING ERRCODE = '42501';
  END IF;
  IF NOT pg_has_role(current_user, 'draqen_definer', 'SET') THEN
    RAISE EXCEPTION 'ops.check_roles: the migration role % cannot SET ROLE draqen_definer; run GRANT draqen_definer TO % WITH SET TRUE, INHERIT FALSE, ADMIN FALSE (and, for a role other than draqen_migrate or draqen_owner, ALTER DATABASE % SET draqen.migration_roles = ''%'')',
      current_user, current_user, current_database(), current_user USING ERRCODE = '42501';
  END IF;
END
$f$;
REVOKE ALL ON FUNCTION ops.role_report(boolean), ops.check_roles(boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION ops.role_report(boolean) TO draqen_app, draqen_worker, draqen_system;
SELECT ops.check_roles();

-- app.set_context: first statement of every tenant transaction. Validates the arguments, sets the GUCs transaction-locally and returns the epoch pair.
-- Epochs (DEC-2, 01 3.1.2): workspaces.roles_epoch and workspace_members.authz_epoch do not exist yet (identity tables arrive with F01 and U66),
-- so there is nothing real to read. A constant positive pair would let a cache serve a revoked allow, so this interim returns (0, 0): zero is
-- the documented "not loaded" value of reqctx.Epochs, every authorization and visibility cache refuses to store or serve under a zero pair
-- (authz load.go and plan.go, visibility memo.go) and reads fresh state in the same transaction. F00-U66 replaces the body with the real reads.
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
  RETURN QUERY SELECT 0::bigint, 0::bigint;
END
$f$;

-- NULL-workspace system job: the payload is readable only through this function (the system role has no SELECT on jobs.payload)
CREATE OR REPLACE FUNCTION ops.system_job_payload(p_id uuid, p_token text) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog AS $f$
  SELECT j.payload FROM public.jobs j WHERE j.id = p_id AND j.locked_by = p_token AND j.state = 'running' AND j.workspace_id IS NULL
$f$;

-- NULL-workspace outbox rows (instance events): the envelope is readable only through this function, never as a column (the system role has no SELECT on
-- outbox.envelope). It serves consumers of instance events (PR #46); a tenant row of the same id returns NULL, whatever the context GUC says.
CREATE OR REPLACE FUNCTION ops.system_outbox_envelope(p_id uuid, p_at timestamptz) RETURNS jsonb LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$
  SELECT envelope FROM public.outbox WHERE id = p_id AND created_at = p_at AND workspace_id IS NULL
$f$;

-- instance defaults of feature flags (workspace_id IS NULL) with tenant precedence, as a barrier view over rows the definer role may read;
-- draqen_app has no privilege on feature_flags itself. Both views are OWNED by draqen_definer (NOBYPASSRLS, verified by ops.check_roles), because
-- a view runs with its owner's identity: owned by the migration role, a superuser or BYPASSRLS owner would show every workspace's flags and a
-- non-inheriting membership would hide the defaults. The ownership change is the LAST statement block of this file (after it the migration role can no longer GRANT or
-- REVOKE on the views); CREATE on public is lent to draqen_definer for it only, inside this transaction.
CREATE POLICY instance_defaults ON feature_flags FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
CREATE POLICY definer_system_payload ON jobs FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
CREATE POLICY definer_instance_envelope ON outbox FOR SELECT TO draqen_definer USING (workspace_id IS NULL);
CREATE VIEW feature_flags_effective WITH (security_barrier = true) AS
  SELECT DISTINCT ON (f.key) f.key, f.is_enabled, f.rollout_percent, f.payload, f.expires_at, f.updated_at, (f.workspace_id IS NULL) AS instance_default
  FROM feature_flags f ORDER BY f.key, f.workspace_id NULLS LAST;
CREATE VIEW instance_config_public WITH (security_barrier = true) AS
  SELECT c.key, c.value, c.description, c.version, c.updated_at FROM instance_config c WHERE c.is_public AND NOT c.is_secret;

-- system-role policies (explicit, TO draqen_system): the only cross-tenant paths, each limited by column grants below.
-- PostgreSQL ORs permissive policies, and every tenant table already carries the PUBLIC ws_isolation policy keyed on the forgeable
-- app.workspace_id GUC (a bug guard, not a boundary, 01 3.0.1). So a permissive system policy can never narrow anything: the nil-workspace
-- limits below are RESTRICTIVE policies TO draqen_system, which are ANDed with whatever else applies whatever the GUC says.
-- Cross-tenant by design and nothing else: jobs (claim: read and update lifecycle columns), outbox (relay: metadata read, mark and retry columns).
-- Instance rows only (workspace_id IS NULL, or the nil uuid for the scheduler ledger): inserts into jobs, outbox and consumer_inbox, and every
-- read and write of consumer_inbox and daily_job_runs. UPDATE grants never include workspace_id, so a row cannot be moved to a tenant.
CREATE POLICY system_claim_read ON jobs FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_claim_write ON jobs FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);
CREATE POLICY system_claim_insert ON jobs FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL);
CREATE POLICY system_insert_nil_only ON jobs AS RESTRICTIVE FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL);
CREATE POLICY system_relay_read ON outbox FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_relay_write ON outbox FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);
-- the one event the relay itself raises (events catalogue: system.outbox_lag_alert, instance event, emitted by the tick-health relay tick)
CREATE POLICY system_alert_insert ON outbox FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL AND type = 'system.outbox_lag_alert');
CREATE POLICY system_insert_nil_only ON outbox AS RESTRICTIVE FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL AND type = 'system.outbox_lag_alert');
CREATE POLICY system_inbox_read ON consumer_inbox FOR SELECT TO draqen_system USING (workspace_id IS NULL);
CREATE POLICY system_inbox_insert ON consumer_inbox FOR INSERT TO draqen_system WITH CHECK (workspace_id IS NULL);
CREATE POLICY system_nil_only ON consumer_inbox AS RESTRICTIVE FOR ALL TO draqen_system USING (workspace_id IS NULL) WITH CHECK (workspace_id IS NULL);
CREATE POLICY system_seal_read ON audit_log FOR SELECT TO draqen_system USING (true);
CREATE POLICY system_seal_write ON audit_log FOR UPDATE TO draqen_system USING (true) WITH CHECK (true);
CREATE POLICY system_runs ON daily_job_runs TO draqen_system USING (workspace_id = '00000000-0000-0000-0000-000000000000') WITH CHECK (workspace_id = '00000000-0000-0000-0000-000000000000');
CREATE POLICY system_nil_only ON daily_job_runs AS RESTRICTIVE FOR ALL TO draqen_system USING (workspace_id = '00000000-0000-0000-0000-000000000000') WITH CHECK (workspace_id = '00000000-0000-0000-0000-000000000000');
CREATE POLICY system_buckets ON rate_limit_buckets TO draqen_system USING (true) WITH CHECK (true);

-- definer functions: owner draqen_definer, explicit EXECUTE, nothing for PUBLIC. The privileges are set BEFORE the ownership change: the migration
-- role is a member of draqen_definer WITHOUT inheriting it, so after the transfer it may no longer GRANT or REVOKE on these functions (PostgreSQL
-- would only warn "no privileges could be revoked" and leave PUBLIC with EXECUTE). The final ACLs are asserted by tests/roles.
REVOKE ALL ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean), ops.system_job_payload(uuid, text), ops.system_outbox_envelope(uuid, timestamptz) FROM PUBLIC;
REVOKE ALL ON FUNCTION ops.next_sync_id(int), audit.write(text, text, text, text, uuid, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean), ops.next_sync_id(int) TO draqen_app, draqen_worker;
GRANT EXECUTE ON FUNCTION audit.write(text, text, text, text, uuid, jsonb) TO draqen_app;
GRANT EXECUTE ON FUNCTION ops.system_job_payload(uuid, text), ops.system_outbox_envelope(uuid, timestamptz) TO draqen_system;
GRANT EXECUTE ON FUNCTION audit.check_metadata(jsonb), audit.payload_canonical(public.audit_payloads) TO draqen_definer;
GRANT CREATE ON SCHEMA ops, audit, app TO draqen_definer;
ALTER FUNCTION ops.next_sync_id(int) OWNER TO draqen_definer;
ALTER FUNCTION audit.write(text, text, text, text, uuid, jsonb) OWNER TO draqen_definer;
ALTER FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) OWNER TO draqen_definer;
ALTER FUNCTION ops.system_job_payload(uuid, text) OWNER TO draqen_definer;
ALTER FUNCTION ops.system_outbox_envelope(uuid, timestamptz) OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA ops, audit, app FROM draqen_definer;
GRANT USAGE ON SCHEMA app, ops, audit TO draqen_definer;
GRANT USAGE ON SCHEMA app, ops TO draqen_app, draqen_worker;
GRANT USAGE ON SCHEMA audit TO draqen_app;
GRANT USAGE ON SCHEMA ops TO draqen_system;
GRANT USAGE ON SCHEMA platform TO draqen_app, draqen_system;

-- what the definer functions touch (RLS applies to the definer role too: its policies are the GUC policy and the two TO draqen_definer ones)
GRANT SELECT, INSERT, UPDATE (last_sync_id, updated_at) ON workspace_sync TO draqen_definer;
GRANT SELECT, INSERT ON audit_log, audit_log_default, audit_log_2026_11, audit_log_2026_12, audit_log_2027_01, audit_log_2027_02, audit_payloads, audit_payloads_default, audit_payloads_2026_11, audit_payloads_2026_12, audit_payloads_2027_01, audit_payloads_2027_02 TO draqen_definer;
GRANT SELECT (id, workspace_id, locked_by, state, payload) ON jobs TO draqen_definer;
GRANT SELECT (id, created_at, workspace_id, envelope) ON outbox, outbox_default, outbox_2026_11_22, outbox_2026_11_23, outbox_2026_11_24, outbox_2026_11_25, outbox_2026_11_26, outbox_2026_11_27, outbox_2026_11_28, outbox_2026_11_29, outbox_2026_11_30, outbox_2026_12_01, outbox_2026_12_02, outbox_2026_12_03, outbox_2026_12_04, outbox_2026_12_05, outbox_2026_12_06, outbox_2026_12_07, outbox_2026_12_08, outbox_2026_12_09, outbox_2026_12_10, outbox_2026_12_11, outbox_2026_12_12, outbox_2026_12_13, outbox_2026_12_14, outbox_2026_12_15, outbox_2026_12_16, outbox_2026_12_17, outbox_2026_12_18, outbox_2026_12_19, outbox_2026_12_20, outbox_2026_12_21, outbox_2026_12_22, outbox_2026_12_23 TO draqen_definer;
GRANT SELECT (key, workspace_id, is_enabled, rollout_percent, payload, expires_at, updated_at) ON feature_flags TO draqen_definer;
GRANT SELECT (key, value, description, version, updated_at, is_public, is_secret) ON instance_config TO draqen_definer;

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
GRANT SELECT (id, created_at, workspace_id, sync_id, seq, type, ordering_key, topics, relayed_at, attempts, next_attempt_at),
  UPDATE (relayed_at, attempts, next_attempt_at),
  INSERT (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key) ON outbox, outbox_default, outbox_2026_11_22, outbox_2026_11_23, outbox_2026_11_24, outbox_2026_11_25, outbox_2026_11_26, outbox_2026_11_27, outbox_2026_11_28, outbox_2026_11_29, outbox_2026_11_30, outbox_2026_12_01, outbox_2026_12_02, outbox_2026_12_03, outbox_2026_12_04, outbox_2026_12_05, outbox_2026_12_06, outbox_2026_12_07, outbox_2026_12_08, outbox_2026_12_09, outbox_2026_12_10, outbox_2026_12_11, outbox_2026_12_12, outbox_2026_12_13, outbox_2026_12_14, outbox_2026_12_15, outbox_2026_12_16, outbox_2026_12_17, outbox_2026_12_18, outbox_2026_12_19, outbox_2026_12_20, outbox_2026_12_21, outbox_2026_12_22, outbox_2026_12_23 TO draqen_system;
GRANT SELECT, INSERT, UPDATE ON outbox_relay_state TO draqen_system;
GRANT SELECT, INSERT ON consumer_inbox, consumer_inbox_default, consumer_inbox_2026_11_22, consumer_inbox_2026_11_23, consumer_inbox_2026_11_24, consumer_inbox_2026_11_25, consumer_inbox_2026_11_26, consumer_inbox_2026_11_27, consumer_inbox_2026_11_28, consumer_inbox_2026_11_29, consumer_inbox_2026_11_30, consumer_inbox_2026_12_01, consumer_inbox_2026_12_02, consumer_inbox_2026_12_03, consumer_inbox_2026_12_04, consumer_inbox_2026_12_05, consumer_inbox_2026_12_06, consumer_inbox_2026_12_07, consumer_inbox_2026_12_08, consumer_inbox_2026_12_09, consumer_inbox_2026_12_10, consumer_inbox_2026_12_11, consumer_inbox_2026_12_12, consumer_inbox_2026_12_13, consumer_inbox_2026_12_14, consumer_inbox_2026_12_15, consumer_inbox_2026_12_16, consumer_inbox_2026_12_17, consumer_inbox_2026_12_18, consumer_inbox_2026_12_19, consumer_inbox_2026_12_20, consumer_inbox_2026_12_21, consumer_inbox_2026_12_22, consumer_inbox_2026_12_23 TO draqen_system;
GRANT SELECT (id, created_at, workspace_id, workspace_seq, prev_hash, row_hash, sealed_at), UPDATE (workspace_seq, prev_hash, row_hash, sealed_at) ON audit_log, audit_log_default, audit_log_2026_11, audit_log_2026_12, audit_log_2027_01, audit_log_2027_02 TO draqen_system;
GRANT SELECT, INSERT, UPDATE (state, row_estimate, size_bytes, held_rows, archive_s3_key, detached_at, dropped_at) ON partition_registry TO draqen_system;
GRANT SELECT, INSERT, UPDATE (ran_at) ON daily_job_runs TO draqen_system;
GRANT SELECT, INSERT, UPDATE, DELETE ON rate_limit_buckets TO draqen_system;

-- explicit denials: nothing for PUBLIC, and no runtime role reads credentials, instance_config or the registries
REVOKE ALL ON feature_flags_effective, instance_config_public, workspace_sync, outbox_relay_state, partition_registry, job_kinds, jobs FROM PUBLIC;
REVOKE ALL ON SCHEMA app FROM PUBLIC;

-- the views change owner last, after every privilege on them is set
GRANT CREATE ON SCHEMA public TO draqen_definer;
ALTER VIEW feature_flags_effective OWNER TO draqen_definer;
ALTER VIEW instance_config_public OWNER TO draqen_definer;
REVOKE CREATE ON SCHEMA public FROM draqen_definer;

-- the final audit: the definer functions and views are now transferred, and the same report runs at every process start (db.AssertRoleGraph)
SELECT ops.check_roles(true);
