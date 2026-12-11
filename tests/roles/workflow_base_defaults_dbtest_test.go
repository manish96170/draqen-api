//go:build dbtest

package roles

import "testing"

// F06-01: team_role_defaults and project_role_defaults (3.17, 3.18): role fields only, one user for a user field, explicit "no default" rows, composite tenant keys.
func TestWorkflowRoleDefaults(t *testing.T) {
	e := setup(t)
	e.configFixtureRows(t)
	su := e.conn(t, "postgres", "draqen")
	w := "'" + wsA.String() + "'"
	fld := func(key, typ, role string) string {
		return `INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, sort_key, is_role_field) VALUES (` + wq(key) + `, ` + w + `, '` + key + `', '` + typ + `', '{}', 'b', ` + role + `)`
	}
	team := func(field, typ, user string) string {
		return `INSERT INTO team_role_defaults (id, workspace_id, team_id, field_id, issue_type_id, user_id, sort_key) VALUES (gen_random_uuid(), ` + w + `, ` + wq("t1") + `, ` + field + `, ` + typ + `, ` + user + `, 'a')`
	}
	proj := func(field, user string) string {
		return `INSERT INTO project_role_defaults (id, workspace_id, project_id, field_id, user_id, sort_key) VALUES (gen_random_uuid(), ` + w + `, ` + wq("p1") + `, ` + field + `, ` + user + `, 'a')`
	}
	runIdTries(t, su, []idTry{
		{"a role field of one user", fld("lead", "user", "true"), ""},
		{"a role field of many users", fld("devs", "multiuser", "true"), ""},
		{"team default of a field that is no role field", team(wq("cf1"), "NULL", wq("u1")), "23514"},
		{"project default of a field that is no role field", proj(wq("cf1"), wq("u1")), "23514"},
		{"team default of a missing field", team("gen_random_uuid()", "NULL", wq("u1")), "23514"},
		{"team default of a field of another workspace", team(wsB_("cf1"), "NULL", wq("u1")), "23514"},
		{"team default of a user who is no member", team(wq("lead"), "NULL", "gen_random_uuid()"), "23503"},
		{"team default of a type of another workspace", team(wq("lead"), wsB_("it1"), wq("u1")), "23503"},
		{"team default of a team of another workspace", `INSERT INTO team_role_defaults (id, workspace_id, team_id, field_id, user_id, sort_key) VALUES (gen_random_uuid(), ` + w + `, ` + wsB_("t1") + `, ` + wq("lead") + `, ` + wq("u1") + `, 'a')`, "23503"},
		{"first user of a user field", team(wq("lead"), "NULL", wq("u1")), ""},
		{"second user of a user field and team", team(wq("lead"), "NULL", wq("u3")), "23514"},
		{"the same user twice", team(wq("devs"), "NULL", wq("u1")) + `; ` + team(wq("devs"), "NULL", wq("u1")), "23505"},
		{"a user of the field for one type is another scope", team(wq("lead"), wq("it1"), wq("u3")), ""},
		{"the explicit no-default row", team(wq("lead"), "NULL", "NULL"), ""},
		{"the no-default row twice", team(wq("lead"), "NULL", "NULL"), "23505"},
		{"two users of a multiuser field", team(wq("devs"), "NULL", wq("u1")) + `; ` + team(wq("devs"), "NULL", wq("u3")), ""},
		{"moving a second user onto a user field", `UPDATE team_role_defaults SET field_id = ` + wq("lead") + ` WHERE field_id = ` + wq("devs") + ` AND user_id = ` + wq("u3"), "23514"},
		{"first project user of a user field", proj(wq("lead"), wq("u1")), ""},
		{"second project user of a user field", proj(wq("lead"), wq("u3")), "23514"},
		{"the project no-default row twice", proj(wq("devs"), "NULL") + `; ` + proj(wq("devs"), "NULL"), "23505"},
		{"project users of a multiuser field", proj(wq("devs"), wq("u1")) + `; ` + proj(wq("devs"), wq("u3")), ""},
		{"project default of a user who is no member", proj(wq("devs"), "gen_random_uuid()"), "23503"},
		{"deleting the field cascades to the project defaults", `DELETE FROM team_role_defaults WHERE field_id = ` + wq("devs") + `; DELETE FROM custom_field_defs WHERE id = ` + wq("devs") + `; SELECT 1/(SELECT 1 - count(*)::int FROM project_role_defaults WHERE field_id = ` + wq("devs") + `)`, ""},
	})
}
