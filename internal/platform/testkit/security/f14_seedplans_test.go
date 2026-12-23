//go:build dbtest

package security

// Plan statements of the F14-44 tables: one real INSERT of a new row for the context workspace. Parents are the rows of the F14 prerequisite (testdata/f14_prereq.sql: md5(workspace || tag)), of the
// identity prerequisite (t1, is1) or a CTE that creates a new one (a unique key per parent). The owner step runs them.
func f14row(table, cols, vals string) string {
	return `INSERT INTO public.` + table + ` (id, workspace_id, ` + cols + `) VALUES (gen_random_uuid(), ` + w0 + `, ` + vals + `)`
}

const (
	f14u    = user1 + `::uuid`
	f14json = `'{"en":"x"}'`
)

func f14Version() string {
	return `WITH p AS (INSERT INTO public.sla_policies (id, workspace_id, name) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + `) RETURNING id), ` +
		`v AS (INSERT INTO public.sla_policy_versions (id, workspace_id, policy_id, version, created_by_id) SELECT gen_random_uuid(), ` + w0 + `, id, 1, ` + f14u + ` FROM p RETURNING id) `
}

func f14Timer(name string) string {
	return newIssueCTE("i") + `, ` + name + ` AS (INSERT INTO public.issue_sla (id, workspace_id, issue_id, metric, policy_id, policy_version_id, calendar_id, calendar_version, time_mode, target_s, started_at) SELECT gen_random_uuid(), ` + w0 +
		`, i.id, 'resolution', ` + pid("pol1") + `, ` + pid("polv1") + `, ` + pid("cal1") + `, 1, 'business', 3600, now() FROM i RETURNING id, issue_id) `
}

func f14Customer(name string) string {
	return name + ` AS (INSERT INTO public.customers (id, workspace_id, name, slug) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + `, 's' || substr(` + rnd + `, 1, 12)) RETURNING id)`
}

func f14Parties() string { return `WITH ` + f14Customer("a") + `, ` + f14Customer("b") + `, ` }

const f14MergeInsert = `INSERT INTO public.customer_merges (id, workspace_id, source_customer_id, target_customer_id, performed_by_id, source_snapshot) SELECT gen_random_uuid(), ` + w0 + `, a.id, b.id, ` + f14u + `, '{}' FROM a, b`

func f14Message(name string) string {
	return `WITH ` + name + ` AS (INSERT INTO public.email_messages (id, workspace_id, direction, status, message_id_header, from_address, received_at) VALUES (gen_random_uuid(), ` + w0 + `, 'in', 'received', ` + rnd + `, 'a@b.test', now()) RETURNING id) `
}

var f14Plans = map[string]string{
	"customer_tiers":               f14row("customer_tiers", "key, name, sort_key", `substr(`+rnd+`, 1, 20), 'p', 'a'`),
	"customers":                    f14row("customers", "name, slug", rnd+`, 's' || substr(`+rnd+`, 1, 12)`),
	"customer_health_configs":      f14row("customer_health_configs", "is_enabled", `false`),
	"customer_domains":             f14row("customer_domains", "customer_id, domain", pid("cu1")+`, 'd' || substr(`+rnd+`, 1, 10) || '.test'`),
	"customer_contacts":            f14row("customer_contacts", "customer_id, email", pid("cu1")+`, `+rnd+` || '@x.test'`),
	"customer_notes":               f14row("customer_notes", "customer_id, author_id, body_json, body_text", pid("cu1")+`, `+f14u+`, '{}', 'p'`),
	"customer_requests":            f14row("customer_requests", "customer_id, body_json, body_text", pid("cu1")+`, '{}', 'p'`),
	"customer_request_issues":      `WITH r AS (INSERT INTO public.customer_requests (id, workspace_id, customer_id, body_json, body_text) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("cu1") + `, '{}', 'p') RETURNING id) INSERT INTO public.customer_request_issues (id, workspace_id, request_id, issue_id, customer_id) SELECT gen_random_uuid(), ` + w0 + `, id, ` + pid("is1") + `, ` + pid("cu1") + ` FROM r`,
	"customer_merges":              f14Parties()[:len(f14Parties())-2] + ` ` + f14MergeInsert,
	"customer_merge_items":         f14Parties() + `m AS (` + f14MergeInsert + ` RETURNING id) INSERT INTO public.customer_merge_items (id, workspace_id, merge_id, entity_type, entity_id) SELECT gen_random_uuid(), ` + w0 + `, id, 'contact', gen_random_uuid() FROM m`,
	"customer_events":              `INSERT INTO public.customer_events (id, workspace_id, customer_id, event_type, actor_type) VALUES (gen_random_uuid(), ` + w0 + `, ` + pid("cu1") + `, 'customer.updated', 'user')`,
	"customer_projects":            `WITH p AS (INSERT INTO public.projects (id, workspace_id, name, slug, status_id, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, ` + rnd + `, 'p' || substr(` + rnd + `, 1, 12), gen_random_uuid(), 'a') RETURNING id) INSERT INTO public.customer_projects (id, workspace_id, customer_id, project_id) SELECT gen_random_uuid(), ` + w0 + `, ` + pid("cu1") + `, id FROM p`,
	"calendars":                    f14row("calendars", "name, time_zone, is_24x7", rnd+`, 'UTC', true`),
	"calendar_hours":               cte("c", "calendars", "name, time_zone, is_24x7", rnd+`, 'UTC', true`) + `INSERT INTO public.calendar_hours (id, workspace_id, calendar_id, weekday, start_minute, end_minute) SELECT gen_random_uuid(), ` + w0 + `, id, 1, 0, 60 FROM c`,
	"holidays":                     f14row("holidays", "calendar_id, holiday_date, name", pid("cal1")+`, current_date + (floor(random() * 100000))::int, 'h'`),
	"sla_calendar_assignments":     cte("t", "teams", "key, name, sort_key", newKey+`, 'p', 'a'`) + `INSERT INTO public.sla_calendar_assignments (id, workspace_id, team_id, calendar_id) SELECT gen_random_uuid(), ` + w0 + `, id, ` + pid("cal1") + ` FROM t`,
	"sla_policies":                 f14row("sla_policies", "name", rnd),
	"sla_policy_versions":          cte("p", "sla_policies", "name", rnd) + `INSERT INTO public.sla_policy_versions (id, workspace_id, policy_id, version, created_by_id) SELECT gen_random_uuid(), ` + w0 + `, id, 1, ` + f14u + ` FROM p`,
	"sla_targets":                  f14Version() + `INSERT INTO public.sla_targets (id, workspace_id, policy_version_id, priority, resolution_s) SELECT gen_random_uuid(), ` + w0 + `, id, 1, 3600 FROM v`,
	"sla_applicability_rules":      f14row("sla_applicability_rules", "sort_key, name, filter, policy_id", `'a', `+rnd+`, '{}', `+pid("pol1")),
	"sla_pause_rules":              cte("s", "statuses", "workflow_id, name_i18n, name_default, category, sort_key", pid("wf1")+`, '{}', `+rnd+`, 'started', 'z'`) + `INSERT INTO public.sla_pause_rules (id, workspace_id, scope, kind, status_id, reason_key, applies_to) SELECT gen_random_uuid(), ` + w0 + `, 'workspace', 'status', id, 'custom', 'all' FROM s`,
	"sla_escalation_steps":         f14Version() + `INSERT INTO public.sla_escalation_steps (id, workspace_id, policy_version_id, metric, trigger_kind, percent) SELECT gen_random_uuid(), ` + w0 + `, id, 'resolution', 'percent', 50 FROM v`,
	"issue_sla":                    newIssueCTE("i") + `INSERT INTO public.issue_sla (id, workspace_id, issue_id, metric, policy_id, policy_version_id, calendar_id, calendar_version, time_mode, target_s, started_at) SELECT gen_random_uuid(), ` + w0 + `, i.id, 'resolution', ` + pid("pol1") + `, ` + pid("polv1") + `, ` + pid("cal1") + `, 1, 'business', 3600, now() FROM i`,
	"issue_sla_pauses":             f14Timer("s") + `INSERT INTO public.issue_sla_pauses (id, workspace_id, issue_sla_id, issue_id, paused_at, reason_key) SELECT gen_random_uuid(), ` + w0 + `, id, issue_id, now(), 'manual' FROM s`,
	"sla_overrides":                f14row("sla_overrides", "issue_sla_id, issue_id, action, reason, actor_id, before, after", pid("isla1")+`, `+pid("is1")+`, 'stop', 'because', `+f14u+`, '{}', '{}'`),
	"canned_response_categories":   f14row("canned_response_categories", "name, sort_key", f14json+`, 'a'`),
	"canned_responses":             f14row("canned_responses", "scope, title, default_language, sort_key", `'workspace', 'p', 'en', 'a'`),
	"canned_response_translations": `WITH c AS (INSERT INTO public.canned_responses (id, workspace_id, scope, title, default_language, sort_key) VALUES (gen_random_uuid(), ` + w0 + `, 'workspace', 'p', 'en', 'a') RETURNING id) INSERT INTO public.canned_response_translations (id, workspace_id, canned_response_id, language_code, body_json, body_text) SELECT gen_random_uuid(), ` + w0 + `, id, 'en', '{}', 'p' FROM c`,
	"macros":                       f14row("macros", "scope, name, actions, sort_key", `'workspace', `+rnd+`, '[]', 'a'`),
	"template_usage_daily":         f14row("template_usage_daily", "entity_type, entity_id, day, user_id", `'macro', gen_random_uuid(), current_date, `+f14u),
	"csat_survey_templates":        f14row("csat_survey_templates", "name, question", rnd+`, `+f14json),
	"csat_surveys":                 newIssueCTE("i") + f14SurveyInsert(),
	"csat_responses":               newIssueCTE("i") + `, s AS (` + f14SurveyInsert() + ` RETURNING id, issue_id) INSERT INTO public.csat_responses (id, workspace_id, survey_id, issue_id, team_id, score, source) SELECT gen_random_uuid(), ` + w0 + `, id, issue_id, ` + pid("t1") + `, 5, 'in_ticket' FROM s`,
	"presence":                     newIssueCTE("i") + `INSERT INTO public.presence (id, workspace_id, issue_id, user_id, client_id) SELECT gen_random_uuid(), ` + w0 + `, i.id, ` + f14u + `, 'c' FROM i`,
	"email_domains":                f14row("email_domains", "domain, dns_records", rnd+` || '.test', '{}'`),
	"intake_sources":               f14row("intake_sources", "kind, name, team_id", `'api', `+rnd+`, `+pid("t1")),
	"email_addresses":              cte("s", "intake_sources", "kind, name, team_id", `'email', `+rnd+`, `+pid("t1")) + `INSERT INTO public.email_addresses (id, workspace_id, intake_source_id, address, inbound_mode) SELECT gen_random_uuid(), ` + w0 + `, id, ` + rnd + ` || '@x.test', 'ses' FROM s`,
	"email_messages":               f14row("email_messages", "direction, status, message_id_header, from_address, received_at", `'in', 'received', `+rnd+`, 'a@b.test', now()`),
	"email_message_attachments":    f14Message("m") + `INSERT INTO public.email_message_attachments (id, workspace_id, email_message_id, disposition, skipped_reason) SELECT gen_random_uuid(), ` + w0 + `, id, 'attachment', 'too_large' FROM m`,
	"issue_email_participants":     f14row("issue_email_participants", "issue_id, email, role", pid("is1")+`, `+rnd+` || '@x.test', 'cc'`),
	"email_suppressions":           f14row("email_suppressions", "address, reason", rnd+` || '@x.test', 'manual'`),
	"email_loop_state":             f14row("email_loop_state", "sender_address", rnd),
}

func f14SurveyInsert() string {
	return `INSERT INTO public.csat_surveys (id, workspace_id, issue_id, template_id, team_id, language_code, scheduled_at, expires_at, token_hash) SELECT gen_random_uuid(), ` + w0 + `, i.id, ` + pid("cst1") + `, ` + pid("t1") +
		`, 'en', now(), now() + interval '1 day', ` + hash + ` || ` + hash + ` FROM i`
}
