-- TEST-ONLY. The real grants are in db/migrations/platform/20260101000500_roles_and_grants.sql (F00-U58). This script gives draqen_app rights on
-- FIXTURE tables only (tables that no migration has touched: relacl IS NULL), re-applied after every owner fixture statement, following the
-- DEC-1 matrix (data-model/01-identity-access.md 4.5): tenant tables get SELECT/INSERT/UPDATE/DELETE, outbox INSERT only, append-only tables
-- SELECT and INSERT, definer-only and credential tables nothing, secret, key, token and verifier-hash columns never. A partition is granted like
-- its parent. The marker comment below is removed by the conformance test (testdb_grants_test.go), which proves that every grant this script
-- would give draqen_app on a real table also exists in the migration.
DO $$ DECLARE r record; cols text; wr text; BEGIN
  FOR r IN SELECT n.nspname, c.relname, c.oid, coalesce((SELECT p.relname FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhparent WHERE i.inhrelid = c.oid), c.relname) AS base
      FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
      WHERE c.relkind IN ('r', 'p') AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
      /*fixture-only*/ AND c.relacl IS NULL LOOP
    CONTINUE WHEN r.base IN ('support_access_grants', 'instance_operator_scopes', 'local_credentials', 'permission_atoms', 'schema_migrations', 'app_releases',
      'instance_config', 'daily_job_runs', 'rate_limit_buckets', 'feature_flags', 'consumer_inbox', 'outbox_relay_state', 'partition_registry', 'licenses', 'audit_chain_heads');
    SELECT string_agg(quote_ident(attname), ', ' ORDER BY attnum) INTO cols FROM pg_attribute
      WHERE attrelid = r.oid AND attnum > 0 AND NOT attisdropped
        AND attname NOT IN ('secret_enc', 'private_key_enc') AND attname !~ '(token|key|verifier).*hash';
    EXECUTE format('REVOKE ALL ON TABLE %I.%I FROM draqen_app', r.nspname, r.relname);
    IF r.base = 'workspace_account_state' THEN
      EXECUTE format('GRANT SELECT (state, scope_type, scope_id, effective_from, expires_at) ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base IN ('job_kinds', 'plans', 'feature_registry', 'plan_entitlements', 'workspace_plans', 'workspace_entitlement_overrides',
        'rate_limit_overrides', 'workspace_sync', 'audit_log', 'audit_payloads', 'audit_anchors', 'setting_defs') THEN
      EXECUTE format('GRANT SELECT (%s) ON %I.%I TO draqen_app', cols, r.nspname, r.relname);
    ELSIF r.base = 'authz_epochs' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (authz_epoch) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.base = 'user_cursors' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (seq) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.base = 'config_epochs' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (fields_epoch, workflow_epoch, terminology_epoch, settings_epoch, branding_epoch, regional_epoch, roles_epoch, rules_epoch, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.base = 'config_drafts' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (title, document, base_version, status, validation, validated_at, published_version_id, version, updated_by_id, published_at, discarded_at, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'config_versions' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'settings' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (value, is_locked, locked_by_id, version, updated_by_id) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'jobs' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.base = 'outbox' THEN
      EXECUTE format('GRANT INSERT (%s) ON %I.%I TO draqen_app', cols, r.nspname, r.relname);
    ELSIF r.base IN ('issue_events', 'ban_events', 'change_log', 'usage_events') THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSE
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (%s) ON %I.%I TO draqen_app', cols, cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    END IF;
  END LOOP;
  GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO draqen_app;
END $$;
