//go:build dbtest

package security

// Plan statements of the config tenant tables: one real INSERT of a new row for the context workspace (parents are the rows of the config prerequisite, md5(workspace || tag), or a CTE that
// creates a new one). The tables that hold one row per workspace or per member insert it once and update it when it exists.
var configPlans = map[string]string{
	"workflow_transitions":    cte("s", "statuses", "workflow_id, name_i18n, name_default, category, sort_key", pid("wf1")+`, '{}', `+rnd+`, 'started', 'z'`) + `INSERT INTO public.workflow_transitions (id, workspace_id, workflow_id, to_status_id, sort_key) SELECT gen_random_uuid(), ` + w0 + `, ` + pid("wf1") + `, id, 'z' FROM s`,
	"workflow_transition_acl": cte("r", "roles", newRole, newRoleV) + `INSERT INTO public.workflow_transition_acl (id, workspace_id, transition_id, subject_type, role_id) SELECT gen_random_uuid(), ` + w0 + `, ` + pid("tr1") + `, 'role', id FROM r`,
	"workflow_gates":          `INSERT INTO public.workflow_gates (id, workspace_id, workflow_id, transition_id, gate_type, config) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("wf1") + `, ` + pid("tr1") + `, 'role_in', '{}')`,
	"team_issue_types":        cte("t", "teams", "key, name, sort_key", newKey+`, 'p', 'a'`) + `INSERT INTO public.team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) SELECT ` + w0 + `, id, ` + pid("it1") + `, ` + pid("wf1") + ` FROM t`,
	"status_visibility":       `INSERT INTO public.status_visibility (id, workspace_id, team_id, status_id, subject_type) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("t2") + `, ` + pid("st1") + `, 'everyone')`,
	"status_deletion_plans":   `INSERT INTO public.status_deletion_plans (id, workspace_id, workflow_id, status_id, replacements, requested_by_id) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("wf1") + `, ` + pid("st1") + `, '[]', ` + user1 + `)`,
	"custom_field_defs":       `INSERT INTO public.custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, 'k' || substr(` + rnd + `, 1, 10), 'select', '{}', 'z')`,
	"custom_field_options":    `INSERT INTO public.custom_field_options (id, workspace_id, field_id, key, label_i18n, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("cf1") + `, substr(` + rnd + `, 1, 10), '{}', 'z')`,
	"field_configs":           `INSERT INTO public.field_configs (id, workspace_id, builtin_key) VALUES (gen_random_uuid(), ` + w0 + `, substr(` + rnd + `, 1, 10))`,
	"effective_field_configs": cte("t", "teams", "key, name, sort_key", newKey+`, 'p', 'a'`) + `INSERT INTO public.effective_field_configs (id, workspace_id, team_id, fields, source_map, fields_epoch, etag) SELECT gen_random_uuid(), ` + w0 + `, id, '{}', '{}', 1, 'e' FROM t`,
	"field_change_jobs":       `INSERT INTO public.field_change_jobs (id, workspace_id, field_id, kind, params, requested_by_id) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("cf1") + `, 'convert', '{}', ` + user1 + `)`,
	"field_change_backups":    `INSERT INTO public.field_change_backups (job_id, workspace_id, issue_id) VALUES (` + pid("fj1") + `, ` + w0 + `, ` + pid("issue1") + `)`,
	"config_references":       `INSERT INTO public.config_references (id, workspace_id, referrer_type, referrer_id, target_type, target_id, ref_path) VALUES (gen_random_uuid(), ` + w0 + `, 'rule', gen_random_uuid(), 'status', gen_random_uuid(), '')`,
	"terminology": `INSERT INTO public.terminology (workspace_id, term_key, language, singular, plural) SELECT ` + w0 + `, k, l.code, 'a', 'b' FROM unnest(ARRAY['issue', 'sub_issue', 'team', 'project', 'milestone', 'cycle', 'customer', 'label', 'component', 'version', 'workspace', 'status', 'priority', 'resolution']) k, public.languages l ` +
		`WHERE NOT EXISTS (SELECT 1 FROM public.terminology x WHERE x.workspace_id = ` + w0 + ` AND x.term_key = k AND x.language = l.code) LIMIT 1`,
	"workspace_languages": `INSERT INTO public.workspace_languages (workspace_id, language_code, sort_key) SELECT ` + w0 + `, l.code, 'z' FROM public.languages l ` +
		`WHERE NOT EXISTS (SELECT 1 FROM public.workspace_languages x WHERE x.workspace_id = ` + w0 + ` AND x.language_code = l.code) LIMIT 1`,
	"workspace_regional":               `INSERT INTO public.workspace_regional (workspace_id) VALUES (` + w0 + `) ON CONFLICT (workspace_id) DO UPDATE SET version = public.workspace_regional.version + 1`,
	"custom_domains":                   `INSERT INTO public.custom_domains (id, workspace_id, hostname, verification_token) VALUES (gen_random_uuid(), ` + w0 + `, 'h' || substr(` + rnd + `, 1, 20) || '.example.test', 't')`,
	"branding":                         `INSERT INTO public.branding (id, scope, workspace_id) VALUES (gen_random_uuid(), 'workspace', ` + w0 + `) ON CONFLICT (workspace_id) DO UPDATE SET version = public.branding.version + 1`,
	"blueprints":                       `INSERT INTO public.blueprints (id, workspace_id, key, name_i18n, source) VALUES (gen_random_uuid(), ` + w0 + `, 'k' || substr(` + rnd + `, 1, 12), '{}', 'custom')`,
	"blueprint_versions":               `INSERT INTO public.blueprint_versions (id, workspace_id, blueprint_id, version, format_version, content, parts, checksum) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("bp1") + `, (SELECT coalesce(max(version), 0) + 1 FROM public.blueprint_versions WHERE blueprint_id = ` + pid("bp1") + `), 1, '{}', '{}', 'sha256:x')`,
	"workspace_blueprint_applications": `INSERT INTO public.workspace_blueprint_applications (id, workspace_id, blueprint_id, blueprint_version_id, mode, merge_report) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("bp1") + `, ` + pid("bv1") + `, 'creation', '{}')`,
	"user_prefs": `ALTER TABLE public.users NO FORCE ROW LEVEL SECURITY; SELECT set_config('app.probe_user', gen_random_uuid()::text, true); ` +
		`INSERT INTO public.users (id, kind, email, name, claimed_at) VALUES (current_setting('app.probe_user')::uuid, 'human', ` + rnd + ` || '@example.test', 'probe', now()); ` +
		`INSERT INTO public.workspace_members (id, workspace_id, user_id, member_type, role_id) VALUES (gen_random_uuid(), ` + w0 + `, current_setting('app.probe_user')::uuid, 'internal', ` + pid("r_dev") + `); ` +
		`INSERT INTO public.user_prefs (workspace_id, user_id) VALUES (` + w0 + `, current_setting('app.probe_user')::uuid); ALTER TABLE public.users FORCE ROW LEVEL SECURITY`,
	"ui_string_overrides": `INSERT INTO public.ui_string_overrides (workspace_id, key, language, value) VALUES (` + w0 + `, 'k.' || substr(` + rnd + `, 1, 12), 'en', 'v')`,
}
