package main

import "testing"

func TestRoleSwitchOnlyForTheSetContextWindow(t *testing.T) {
	const f610 = "m/20260101000610_epochs.sql"
	def := ctxFn("app.set_context", ctxSig, "app.workspace_id", "true")
	grant := "GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) TO draqen_app;"
	cases := []struct{ name, file, sql, want string }{
		{"the window of U66", f610, "SET LOCAL ROLE draqen_definer;" + def + grant + "RESET ROLE;", ""},
		{"other file", "m/20260101000700_x.sql", "SET LOCAL ROLE draqen_definer;" + def + "RESET ROLE;", "function-body,role-privilege,role-privilege"},
		{"listed file, another role", f610, "SET LOCAL ROLE draqen_owner;" + def + "RESET ROLE;", "role-privilege,role-privilege"},
		{"session scope", f610, "SET ROLE draqen_definer;" + def + "RESET ROLE;", "role-privilege,role-privilege"},
		{"session authorization", f610, "SET LOCAL SESSION AUTHORIZATION draqen_definer;", "role-privilege"},
		{"window never closed", f610, "SET LOCAL ROLE draqen_definer;" + def, "role-window"},
		{"reset without set", f610, "RESET ROLE;", "role-privilege"},
		{"nested set", f610, "SET LOCAL ROLE draqen_definer;SET LOCAL ROLE draqen_definer;RESET ROLE;", "role-privilege"},
		{"table access as the definer", f610, "SET LOCAL ROLE draqen_definer;" + def + "CREATE TABLE zz (id int);RESET ROLE;", "role-window"},
		{"another function as the definer", f610, "SET LOCAL ROLE draqen_definer;" + ctxFn("app.other", ctxSig, "app.workspace_id", "true") + "RESET ROLE;", "function-body,role-window,role-window"},
		{"reset all", "m/20260101000700_x.sql", "RESET ALL;", "unclassified"},
	}
	for _, c := range cases {
		got := rules(lintTree(t, map[string]string{c.file: c.sql}))
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
