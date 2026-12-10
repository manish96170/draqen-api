//go:build dbtest

package roles

import "testing"

func cq(tag string) string { return wsA_(tag) }

// F03-37: checks, unique keys and triggers of the workflow, transition, gate, team and status tables (3.3 to 3.8).
func TestConfigWorkflowRules(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := "'" + wsA.String() + "'"
	tr := func(from, to, extra string) string {
		return `INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, sort_key` + extra + `) VALUES (gen_random_uuid(), ` + w + `, ` + cq("wf1") + `, ` + from + `, ` + to + `, 'b')`
	}
	acl := func(typ, role, grp, mt string) string {
		return `INSERT INTO workflow_transition_acl (id, workspace_id, transition_id, subject_type, role_id, group_id, member_type) VALUES (gen_random_uuid(), ` + w + `, ` + cq("tr1") + `, '` + typ + `', ` + role + `, ` + grp + `, ` + mt + `)`
	}
	vis := func(typ, role string) string {
		return `INSERT INTO status_visibility (id, workspace_id, team_id, status_id, subject_type, role_id) VALUES (gen_random_uuid(), ` + w + `, ` + cq("t1") + `, ` + cq("st2") + `, '` + typ + `', ` + role + `)`
	}
	runIdTries(t, su, []idTry{
		{"edge to the same status", tr(cq("st1"), cq("st1"), ""), "23514"},
		{"edge twice (deferred unique, checked at once)", tr(cq("st1"), cq("st2"), "") + `; SET CONSTRAINTS ALL IMMEDIATE`, "23505"},
		{"entry edge from any status twice", tr("NULL", cq("st2"), "") + `; ` + tr("NULL", cq("st2"), "") + `; SET CONSTRAINTS ALL IMMEDIATE`, "23505"},
		{"unknown access mode", `UPDATE workflow_transitions SET access_mode = 'x'`, "23514"},
		{"acl role", acl("role", cq("r_dev"), "NULL", "NULL"), "23505"},
		{"acl with two subjects", acl("role", cq("r_dev"), cq("g1"), "NULL"), "23514"},
		{"acl subject type mismatch", acl("group", cq("r_dev"), "NULL", "NULL"), "23514"},
		{"acl member type", acl("member_type", "NULL", "NULL", "'guest'"), ""},
		{"acl unknown member type", acl("member_type", "NULL", "NULL", "'robot'"), "23514"},
		{"acl role of another workspace", acl("role", "md5('"+wsB.String()+"r_dev')::uuid", "NULL", "NULL"), "23503"},
		{"gate with an unknown type", `INSERT INTO workflow_gates (id, workspace_id, workflow_id, transition_id, gate_type, config) VALUES (gen_random_uuid(), ` + w + `, ` + cq("wf1") + `, ` + cq("tr1") + `, 'nope', '{}')`, "23503"},
		{"gate config must be an object", `INSERT INTO workflow_gates (id, workspace_id, workflow_id, transition_id, gate_type, config) VALUES (gen_random_uuid(), ` + w + `, ` + cq("wf1") + `, ` + cq("tr1") + `, 'role_in', '[]')`, "23514"},
		{"gate of a missing transition", `INSERT INTO workflow_gates (id, workspace_id, workflow_id, transition_id, gate_type, config) VALUES (gen_random_uuid(), ` + w + `, ` + cq("wf1") + `, gen_random_uuid(), 'role_in', '{}')`, "23503"},
		{"deleting the transition removes acl and gates", `DELETE FROM workflow_transitions WHERE id = ` + cq("tr1") + `; SELECT 1/(SELECT 1 - count(*)::int FROM workflow_gates WHERE id = ` + cq("gt1") + `)`, ""},
		{"team issue type of a team of another workspace", `INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (` + w + `, md5('` + wsB.String() + `t1')::uuid, gen_random_uuid(), gen_random_uuid())`, "23503"},
		{"same team and issue type twice", `INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (` + w + `, ` + cq("t1") + `, ` + cq("it1") + `, gen_random_uuid())`, "23505"},
		{"visibility for everyone", vis("everyone", "NULL"), ""},
		{"visibility for everyone with a role", vis("everyone", cq("r_dev")), "23514"},
		{"visibility for a role", vis("role", cq("r_dev")), ""},
		{"a second queued plan of one status", `INSERT INTO status_deletion_plans (id, workspace_id, workflow_id, status_id, replacements, requested_by_id, status) VALUES (gen_random_uuid(), ` + w + `, ` + cq("wf1") + `, ` + cq("st1") + `, '[]', ` + cq("u1") + `, 'queued'), (gen_random_uuid(), ` + w + `, ` + cq("wf1") + `, ` + cq("st1") + `, '[]', ` + cq("u1") + `, 'running')`, "23505"},
		{"plan status", `UPDATE status_deletion_plans SET status = 'x'`, "23514"},
	})
}

// F03-37: checks, unique keys and triggers of the custom field tables (3.9 to 3.14, 3.16).
func TestConfigFieldRules(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := "'" + wsA.String() + "'"
	fld := func(key, typ, extra, vals string) string {
		return `INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key` + extra + `) VALUES (gen_random_uuid(), ` + w + `, '` + key + `', '` + typ + `', '{}', 'b'` + vals + `)`
	}
	fc := func(cols, vals string) string {
		return `INSERT INTO field_configs (id, workspace_id, builtin_key, team_id` + cols + `) VALUES (gen_random_uuid(), ` + w + `, 'status', ` + cq("t2") + vals + `)`
	}
	runIdTries(t, su, []idTry{
		{"field key shape", fld("Bad-Key", "text", "", ""), "23514"},
		{"field type", fld("ok_key", "blob", "", ""), "23514"},
		{"field key is never reused", fld("severity", "text", "", ""), "23505"},
		{"role field of a text type", fld("rf", "text", ", is_role_field", ", true"), "23514"},
		{"role field", fld("rf", "user", ", is_role_field", ", true"), ""},
		{"indexed project field", fld("pf", "text", ", entity_type, is_indexed", ", 'project', true"), "23514"},
		{"project field", fld("pf", "text", ", entity_type", ", 'project'"), ""},
		{"text field", fld("text_f", "text", "", ""), ""},
		{"option of a text field", `INSERT INTO custom_field_options (id, workspace_id, field_id, key, label_i18n, sort_key) SELECT gen_random_uuid(), ` + w + `, id, 'o', '{}', 'a' FROM custom_field_defs WHERE key = 'text_f'`, "23514"},
		{"option of a select field", `INSERT INTO custom_field_options (id, workspace_id, field_id, key, label_i18n, sort_key) VALUES (gen_random_uuid(), ` + w + `, ` + cq("cf1") + `, 'low', '{}', 'b')`, ""},
		{"option key twice", `INSERT INTO custom_field_options (id, workspace_id, field_id, key, label_i18n, sort_key) VALUES (gen_random_uuid(), ` + w + `, ` + cq("cf1") + `, 'high', '{}', 'c')`, "23505"},
		{"option colour", `UPDATE custom_field_options SET color = 'red'`, "23514"},
		{"layer with neither field", `INSERT INTO field_configs (id, workspace_id) VALUES (gen_random_uuid(), ` + w + `)`, "23514"},
		{"layer level", fc("", "") + `; SELECT 1/(SELECT count(*)::int FROM field_configs WHERE builtin_key = 'status' AND level = 1)`, ""},
		{"layer twice", fc("", "") + `; ` + fc("", ""), "23505"},
		{"on_transition without targets", fc(", required_mode", ", 'on_transition'"), "23514"},
		{"mode", fc(", required_mode", ", 'sometimes'"), "23514"},
		{"targets without the mode", fc(", required_status_categories", ", '{completed}'"), "23514"},
		{"unknown category", `UPDATE field_configs SET required_mode = 'on_transition', required_status_categories = '{done}' WHERE id = ` + cq("fc1"), "23514"},
		{"on_transition with a category", `UPDATE field_configs SET required_mode = 'on_transition', required_status_categories = '{completed}' WHERE id = ` + cq("fc1"), ""},
		{"static default without a value", `UPDATE field_configs SET default_kind = 'static' WHERE id = ` + cq("fc1"), "23514"},
		{"restricted without editable_by", `UPDATE field_configs SET edit_mode = 'restricted' WHERE id = ` + cq("fc1"), "23514"},
		{"editable_by without restricted", `UPDATE field_configs SET editable_by = '{}' WHERE id = ` + cq("fc1"), "23514"},
		{"restricted with editable_by", `UPDATE field_configs SET edit_mode = 'restricted', editable_by = '{"role_ids": []}' WHERE id = ` + cq("fc1"), ""},
		{"cache row twice for a team and no type", `INSERT INTO effective_field_configs (id, workspace_id, team_id, fields, source_map, fields_epoch, etag) VALUES (gen_random_uuid(), ` + w + `, ` + cq("t1") + `, '{}', '{}', 1, 'x')`, "23505"},
		{"two active jobs of one field", `INSERT INTO field_change_jobs (id, workspace_id, field_id, kind, params, requested_by_id, status) VALUES (gen_random_uuid(), ` + w + `, ` + cq("cf1") + `, 'backfill', '{}', ` + cq("u1") + `, 'queued'), (gen_random_uuid(), ` + w + `, ` + cq("cf1") + `, 'backfill', '{}', ` + cq("u1") + `, 'running')`, "23505"},
		{"job kind", `UPDATE field_change_jobs SET kind = 'x'`, "23514"},
		{"backup row twice", `INSERT INTO field_change_backups (job_id, workspace_id, issue_id) VALUES (` + cq("fj1") + `, ` + w + `, ` + cq("is1") + `)`, "23505"},
		{"deleting the job removes its backups", `DELETE FROM field_change_jobs WHERE id = ` + cq("fj1") + `; SELECT 1/(SELECT 1 - count(*)::int FROM field_change_backups WHERE job_id = ` + cq("fj1") + `)`, ""},
		{"reference types", `UPDATE config_references SET referrer_type = 'x'`, "23514"},
		{"reference twice", `INSERT INTO config_references (id, workspace_id, referrer_type, referrer_id, target_type, target_id, ref_path) VALUES (gen_random_uuid(), ` + w + `, 'rule', ` + cq("ru1") + `, 'status', ` + cq("st1") + `, '')`, "23505"},
	})
}
