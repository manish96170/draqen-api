-- TEST-ONLY and UNAPPROVED (the roles migration of U58 or F27-I02 owns the real grants). Applied to the template and again after every
-- owner fixture statement, so no object ever keeps a grant outside the DEC-1 matrix (data-model/01-identity-access.md 4.5): tenant tables get
-- SELECT/INSERT/UPDATE/DELETE, outbox INSERT only, other append-only tables SELECT and INSERT, definer-only and credential tables nothing,
-- workspace_account_state a column SELECT, and secret, key, token and verifier-hash columns are never readable or writable by draqen_app.
DO $$ DECLARE s text; r record; cols text; wr text; BEGIN
  FOR s IN SELECT nspname FROM pg_namespace WHERE nspname NOT LIKE 'pg\_%' AND nspname <> 'information_schema' LOOP
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO draqen_app', s);
    EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA %I FROM draqen_app', s);
    EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %I TO draqen_app', s);
  END LOOP;
  FOR r IN SELECT n.nspname, c.relname, c.oid FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
      WHERE c.relkind IN ('r', 'p') AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema' LOOP
    CONTINUE WHEN r.relname IN ('support_access_grants', 'instance_operator_scopes', 'local_credentials', 'permission_atoms', 'schema_migrations', 'app_releases');
    -- data-model 06 runtime tables (F00-U81): system-only and secret-bearing tables get nothing, instance registries and plan/flag/override
    -- tables are read-only, jobs is INSERT plus history SELECT (9.1); idempotency_keys, usage_counters and api_usage_hourly keep tenant DML
    CONTINUE WHEN r.relname IN ('instance_config', 'daily_job_runs', 'rate_limit_buckets');
    SELECT string_agg(quote_ident(attname), ', ' ORDER BY attnum) INTO cols FROM pg_attribute
      WHERE attrelid = r.oid AND attnum > 0 AND NOT attisdropped
        AND attname NOT IN ('secret_enc', 'private_key_enc') AND attname !~ '(token|key|verifier).*hash';
    IF r.relname = 'workspace_account_state' THEN
      EXECUTE format('GRANT SELECT (state, scope_type, scope_id, effective_from, expires_at) ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.relname IN ('job_kinds', 'plans', 'feature_registry', 'plan_entitlements', 'workspace_plans', 'workspace_entitlement_overrides',
        'rate_limit_overrides', 'feature_flags') THEN
      EXECUTE format('GRANT SELECT (%s) ON %I.%I TO draqen_app', cols, r.nspname, r.relname);
    ELSIF r.relname = 'jobs' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.relname = 'outbox' THEN
      EXECUTE format('GRANT INSERT (%s) ON %I.%I TO draqen_app', cols, r.nspname, r.relname);
    ELSIF r.relname IN ('issue_events', 'audit_log', 'ban_events') THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSE
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (%s) ON %I.%I TO draqen_app', cols, cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    END IF;
  END LOOP;
END $$;
GRANT SELECT ON platform.app_releases TO draqen_app;
