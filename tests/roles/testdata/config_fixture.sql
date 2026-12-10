-- One workspace of the config fixture on top of the identity fixture (:WS: is the workspace uuid). Ids are md5(workspace || tag)::uuid. Foreign keys into later modules (workflows, statuses,
-- issue types) are plain uuids because those keys do not exist yet.
INSERT INTO workspace_languages (workspace_id, language_code, sort_key) VALUES (':WS:', 'en', 'a'), (':WS:', 'es', 'b');
INSERT INTO workspace_regional (workspace_id, default_language) VALUES (':WS:', 'en');
INSERT INTO terminology (workspace_id, term_key, language, singular, plural) VALUES (':WS:', 'issue', 'en', 'Ticket', 'Tickets');
INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, sort_key) VALUES (md5(':WS:' || 'tr1')::uuid, ':WS:', md5(':WS:' || 'wf1')::uuid, md5(':WS:' || 'st1')::uuid, md5(':WS:' || 'st2')::uuid, 'a');
INSERT INTO workflow_transition_acl (id, workspace_id, transition_id, subject_type, role_id) VALUES (md5(':WS:' || 'acl1')::uuid, ':WS:', md5(':WS:' || 'tr1')::uuid, 'role', md5(':WS:' || 'r_dev')::uuid);
INSERT INTO workflow_gates (id, workspace_id, workflow_id, transition_id, gate_type, config) VALUES (md5(':WS:' || 'gt1')::uuid, ':WS:', md5(':WS:' || 'wf1')::uuid, md5(':WS:' || 'tr1')::uuid, 'role_in', '{}');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', md5(':WS:' || 't1')::uuid, md5(':WS:' || 'it1')::uuid, md5(':WS:' || 'wf1')::uuid);
INSERT INTO status_visibility (id, workspace_id, team_id, status_id, subject_type) VALUES (md5(':WS:' || 'sv1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, md5(':WS:' || 'st1')::uuid, 'everyone');
INSERT INTO status_deletion_plans (id, workspace_id, workflow_id, status_id, replacements, requested_by_id) VALUES (md5(':WS:' || 'sp1')::uuid, ':WS:', md5(':WS:' || 'wf1')::uuid, md5(':WS:' || 'st1')::uuid, '[]', md5(':WS:' || 'u1')::uuid);
INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key) VALUES (md5(':WS:' || 'cf1')::uuid, ':WS:', 'severity', 'select', '{"en": "Severity"}', 'a');
INSERT INTO custom_field_options (id, workspace_id, field_id, key, label_i18n, sort_key) VALUES (md5(':WS:' || 'co1')::uuid, ':WS:', md5(':WS:' || 'cf1')::uuid, 'high', '{"en": "High"}', 'a');
INSERT INTO field_configs (id, workspace_id, builtin_key) VALUES (md5(':WS:' || 'fc1')::uuid, ':WS:', 'title');
INSERT INTO effective_field_configs (id, workspace_id, team_id, fields, source_map, fields_epoch, etag) VALUES (md5(':WS:' || 'ef1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, '{}', '{}', 1, 'e');
INSERT INTO field_change_jobs (id, workspace_id, field_id, kind, params, requested_by_id) VALUES (md5(':WS:' || 'fj1')::uuid, ':WS:', md5(':WS:' || 'cf1')::uuid, 'convert', '{}', md5(':WS:' || 'u1')::uuid);
INSERT INTO field_change_backups (job_id, workspace_id, issue_id) VALUES (md5(':WS:' || 'fj1')::uuid, ':WS:', md5(':WS:' || 'is1')::uuid);
INSERT INTO config_references (id, workspace_id, referrer_type, referrer_id, target_type, target_id, ref_path) VALUES (md5(':WS:' || 'cr1')::uuid, ':WS:', 'rule', md5(':WS:' || 'ru1')::uuid, 'status', md5(':WS:' || 'st1')::uuid, '');
INSERT INTO custom_domains (id, workspace_id, hostname, verification_token) VALUES (md5(':WS:' || 'cd1')::uuid, ':WS:', 'pending-' || replace(':WS:', '-', '') || '.example.test', 't'), (md5(':WS:' || 'cd2')::uuid, ':WS:', 'active-' || replace(':WS:', '-', '') || '.example.test', 't');
UPDATE custom_domains SET status = 'active' WHERE id = md5(':WS:' || 'cd2')::uuid;
INSERT INTO branding (id, scope, workspace_id) VALUES (md5(':WS:' || 'br1')::uuid, 'workspace', ':WS:');
INSERT INTO blueprints (id, workspace_id, key, name_i18n, source) VALUES (md5(':WS:' || 'bp1')::uuid, ':WS:', 'mine', '{"en": "Mine"}', 'custom');
INSERT INTO blueprint_versions (id, workspace_id, blueprint_id, version, format_version, content, parts, checksum) VALUES (md5(':WS:' || 'bv1')::uuid, ':WS:', md5(':WS:' || 'bp1')::uuid, 1, 1, '{}', '{issue_types}', 'sha256:x');
INSERT INTO workspace_blueprint_applications (id, workspace_id, blueprint_id, blueprint_version_id, mode, merge_report) VALUES (md5(':WS:' || 'ba1')::uuid, ':WS:', md5(':WS:' || 'bp1')::uuid, md5(':WS:' || 'bv1')::uuid, 'creation', '{}');
INSERT INTO user_prefs (workspace_id, user_id) VALUES (':WS:', md5(':WS:' || 'u1')::uuid);
INSERT INTO ui_string_overrides (workspace_id, key, language, value) VALUES (':WS:', 'nav.inbox', 'en', 'Inbox');
