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
      'instance_config', 'daily_job_runs', 'rate_limit_buckets', 'feature_flags', 'consumer_inbox', 'outbox_relay_state', 'partition_registry', 'partition_job_log', 'licenses', 'audit_chain_heads', 'vouchers',
      -- identity base tables (F02-48): their grants exist in the migration and are column-exact, the generic matrix below would widen them
      'access_requests', 'access_review_items', 'access_reviews', 'api_key_teams', 'api_keys', 'app_users', 'auth_challenges', 'auth_identities', 'auth_realms', 'auth_signing_keys', 'domain_join_rules', 'elevations', 'group_members', 'groups', 'instance_admins', 'instance_auth_realms', 'instance_sessions', 'invitation_shares', 'invitation_teams', 'invitations', 'issue_shares', 'oauth_apps', 'oauth_auth_codes', 'oauth_auth_requests', 'oauth_grants', 'oauth_tokens', 'organization_grants', 'organizations', 'role_assignments', 'role_permissions', 'roles', 'saml_certificates', 'saml_realm_config', 'session_refresh_tokens', 'team_closure', 'team_key_aliases', 'team_members', 'teams', 'user_reference_columns', 'user_sessions', 'users', 'view_as_sessions', 'workspace_members', 'workspace_organizations', 'workspaces',
      -- config base tables (F03-37): their grants exist in the migration and are column-exact, the generic matrix below would widen them
      'blueprint_trusted_keys', 'blueprint_versions', 'blueprints', 'branding', 'config_references', 'custom_domains', 'custom_field_defs', 'custom_field_options', 'effective_field_configs', 'field_change_backups', 'field_change_jobs', 'field_configs', 'languages', 'status_deletion_plans', 'status_visibility', 'team_issue_types', 'terminology', 'ui_string_overrides', 'user_prefs', 'workflow_gates', 'workflow_transition_acl', 'workflow_transitions', 'workspace_blueprint_applications', 'workspace_languages', 'workspace_regional',
      -- issues base tables (F04-U50): their grants exist in the migration and are column-exact, the generic matrix below would widen them
      'attachments', 'checklist_items', 'comments', 'components', 'external_refs', 'files', 'issue_assignees', 'issue_components', 'issue_drafts', 'issue_events', 'issue_labels', 'issue_merges', 'issue_relations', 'issue_stats', 'issue_subscribers', 'issue_support', 'issue_templates', 'issue_text_versions', 'issue_type_rules', 'issue_types', 'issue_undo_entries', 'issues', 'labels', 'mentions', 'reactions', 'resolutions', 'security_default_rules', 'security_level_members', 'security_level_owners', 'security_levels', 'team_counters', 'team_issue_counts', 'worklogs',
      -- planning base tables (F10-92, nine modules): their grants exist in the migrations and are table-exact, the generic matrix below would widen them
      'analytics_cache', 'analytics_watermarks', 'collab_chunks', 'collab_connections', 'collab_tickets_used', 'doc_drafts', 'doc_edit_requests', 'instance_health_state', 'kb_event_buffer', 'kb_slug_redirects', 'cycle_completion_items', 'cycle_completions', 'cycle_snapshots', 'cycles', 'daily_issue_level_counts', 'daily_issue_stats', 'daily_issue_stats_by_customer', 'daily_issue_stats_by_label', 'daily_issue_stats_team', 'daily_time_stats', 'dashboard_role_templates', 'dashboard_schedule_runs', 'dashboard_schedules', 'dashboard_shares', 'dashboard_widgets', 'dashboards', 'doc_rooms', 'doc_snapshots', 'doc_updates', 'document_comments', 'document_links', 'document_templates', 'document_versions', 'documents', 'favorite_folders', 'favorites', 'initiative_updates', 'initiatives', 'issue_versions', 'kb_article_stats_daily', 'kb_article_versions', 'kb_articles', 'kb_audience_scopes', 'kb_categories', 'kb_daily_stats', 'kb_deflections', 'kb_feedback', 'kb_search_log', 'kb_sites', 'kb_translation_groups', 'member_capacity', 'milestones', 'planning_events', 'project_dependencies', 'project_label_assignments', 'project_labels', 'project_members', 'project_resources', 'project_snapshots', 'project_subscribers', 'project_teams', 'project_templates', 'project_updates', 'projects', 'recent_items', 'recent_searches', 'release_pipelines', 'releases', 'saved_view_pins', 'saved_view_shares', 'saved_view_subscription_seen', 'saved_view_subscriptions', 'saved_view_user_state', 'saved_view_versions', 'saved_views', 'share_links', 'sla_stats_daily', 'versions',
      -- workflow base tables (F06-01): their grants exist in the migration and are column-exact (statuses has no DELETE), the generic matrix below would widen them
      'workflows', 'statuses', 'team_role_defaults', 'project_role_defaults',
      -- service desk base tables (F14-44, four modules): their grants exist in the migrations and are table-exact, the generic matrix below would widen them
      'calendar_hours', 'calendars', 'canned_response_categories', 'canned_response_translations', 'canned_responses', 'csat_responses', 'csat_survey_templates', 'csat_surveys', 'customer_contacts', 'customer_domains', 'customer_health_configs', 'customer_merge_items', 'customer_merges', 'customer_projects', 'customer_events', 'customer_notes', 'customer_request_issues', 'customer_requests', 'customer_tiers', 'customers', 'email_addresses', 'email_domains', 'email_loop_state', 'email_message_attachments', 'email_messages', 'email_suppressions', 'holidays', 'intake_sources', 'issue_email_participants', 'issue_sla', 'issue_sla_pauses', 'macros', 'presence', 'sla_applicability_rules', 'sla_calendar_assignments', 'sla_escalation_steps', 'sla_overrides', 'sla_pause_rules', 'sla_policies', 'sla_policy_versions', 'sla_targets', 'template_usage_daily');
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
    ELSIF r.base IN ('voucher_redemptions', 'workspace_discounts', 'seat_snapshots', 'billing_events', 'subscriptions', 'invoices', 'retention_targets', 'purge_runs', 'partition_gate') THEN
      EXECUTE format('GRANT SELECT (%s) ON %I.%I TO draqen_app', cols, r.nspname, r.relname);
    ELSIF r.base IN ('glossaries', 'glossary_entries', 'translation_providers', 'translation_cache', 'translation_usage', 'audit_verifications', 'audit_sinks') THEN
      wr := CASE r.base
        WHEN 'glossaries' THEN 'name, scope, team_id, customer_id, version, is_enabled, updated_at'
        WHEN 'glossary_entries' THEN 'source_lang, term, term_normalized, match_mode, action, replacements, notes, priority, updated_at'
        WHEN 'translation_providers' THEN 'name, priority, config, config_enc, config_dek_wrapped, config_kek_id, native_glossaries, monthly_char_cap, hard_cap, is_enabled, status, last_tested_at, updated_at'
        WHEN 'translation_cache' THEN 'translated_text, applied_terms, glossary_versions, glossary_applied, segment_kind, chars, hits, last_hit_at'
        WHEN 'translation_usage' THEN 'chars_translated, requests, cache_hits, cache_hit_chars, failures, cost_micros'
        WHEN 'audit_verifications' THEN 'status, rows_checked, first_bad_seq, anchor_mismatch, finished_at, report, updated_at'
        ELSE 'name, config, config_enc, config_dek_wrapped, config_kek_id, min_level, categories, is_enabled, cursor_seq, last_delivery_at, last_error_at, consecutive_failures, filter_restricted, updated_at' END;
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (%s) ON %I.%I TO draqen_app', cols, cols, wr, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'retention_policies' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (retention_days, action, is_enabled, last_estimate, version, updated_by_id, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'translation_settings' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (external_providers_allowed, auto_mode_allowed, max_auto_requests_per_hour, cache_idle_days, detect_language, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.base = 'managed_secrets' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (status, rotation_days, expiry_warn_days, current_version_id, next_version_id, version, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.base = 'managed_secret_versions' THEN
      EXECUTE format('GRANT SELECT (id, workspace_id, secret_id, version_no, status, public_cert_pem, fingerprint_sha256, not_before, not_after, created_by_type, created_by_id, activated_at, retired_at, created_at, updated_at), INSERT (%s), UPDATE (status, private_enc, private_dek_wrapped, private_kek_id, activated_at, retired_at, updated_at) ON %I.%I TO draqen_app', cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base IN ('gate_types', 'rule_templates') THEN
      EXECUTE format('GRANT SELECT (%s) ON %I.%I TO draqen_app', cols, r.nspname, r.relname);
    ELSIF r.base IN ('rule_scope_items', 'rule_references', 'rule_chain_visits', 'rule_run_actions') THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'integrations' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (name, scope_type, team_id, variant, base_url, custom_ca_pem, auth_method, config, config_enc, config_dek_wrapped, config_kek_id, config_enc_version, secret_expires_at, status, status_detail, external_account_id, external_account_name, last_checked_at, last_event_at, last_error_at, next_check_at, error_count_24h, connected_by_id, version, deleted_at, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.base = 'user_integration_accounts' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (external_handle, token_enc, token_dek_wrapped, token_kek_id, scopes, status, linked_at, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'integration_event_receipts' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (status, error) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
    ELSIF r.base = 'rules' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (name, description, kind, managed_by_type, managed_by_id, is_enabled, pause_reason, paused_at, trigger_type, definition, definition_schema, definition_hash, config_version_id, published_version_no, has_draft, sort_key, stop_processing, run_as_type, run_as_role_id, owner_id, owner_lost_at, max_chain_depth, allow_rule_origin_events, consecutive_failures, auto_disable_after, debug_until, last_run_at, last_run_status, is_template, template_key, step_count, action_count, version, deleted_at, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'rule_schedules' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (kind, cron, timezone, interval_s, relative, next_fire_at, last_tick_at, claimed_by, claimed_until) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'rule_delays' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (rule_version_no, resume_path, context, recheck, resume_at, state, claimed_by, claimed_until, fired_at, cancel_reason, external_schedule_id, updated_at) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'rule_stats_daily' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (runs, errors, blocked, actions, total_ms) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
      EXECUTE format('GRANT DELETE ON %I.%I TO draqen_app', r.nspname, r.relname);
    ELSIF r.base = 'rule_runs' THEN
      EXECUTE format('GRANT SELECT (%s), INSERT (%s), UPDATE (status, skip_reason, conditions_trace, duration_ms, error_code, error_message, finished_at, counted_toward_quota) ON %I.%I TO draqen_app', cols, cols, r.nspname, r.relname);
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
