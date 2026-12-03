package main

import (
	"strings"
	"testing"
)

func TestRoleSwitchOnlyForTheSetContextWindow(t *testing.T) {
	const f610 = "platform/20260101000610_authz_epochs.sql"
	def, _, _ := strings.Cut(ctxFn("app.set_context", ctxSig, "app.workspace_id", "true"), "REVOKE")
	grant := "GRANT EXECUTE ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) TO draqen_app, draqen_worker;"
	revoke := "REVOKE ALL ON FUNCTION app.set_context(uuid, uuid, text, text, uuid, boolean) FROM PUBLIC;"
	sig := "app.set_context(uuid, uuid, text, text, uuid, boolean)"
	cases := []struct{ name, file, sql, want string }{
		{"the window of U66", f610, "SET LOCAL ROLE draqen_definer;" + def + revoke + grant + "RESET ROLE;", ""},
		{"another module, same version", "n/20260101000610_authz_epochs.sql", "SET LOCAL ROLE draqen_definer;RESET ROLE;", "role-privilege,role-privilege"},
		{"contract lookalike", "platform/20260101000610_authz_epochs.contract.sql", "SET LOCAL ROLE draqen_definer;RESET ROLE;", "role-privilege,role-privilege"},
		{"same module, another name", "platform/20260101000610_other.sql", "SET LOCAL ROLE draqen_definer;RESET ROLE;", "role-privilege,role-privilege"},
		{"extra grant target", f610, "SET LOCAL ROLE draqen_definer;GRANT EXECUTE ON FUNCTION " + sig + ", ops.system_job_payload(uuid, text) TO draqen_app, draqen_worker;RESET ROLE;", "role-window"},
		{"extra grantee", f610, "SET LOCAL ROLE draqen_definer;GRANT EXECUTE ON FUNCTION " + sig + " TO draqen_app, draqen_worker, draqen_system;RESET ROLE;", "role-window"},
		{"grant option", f610, "SET LOCAL ROLE draqen_definer;GRANT EXECUTE ON FUNCTION " + sig + " TO draqen_app, draqen_worker WITH GRANT OPTION;RESET ROLE;", "role-window"},
		{"grant to public", f610, "SET LOCAL ROLE draqen_definer;GRANT EXECUTE ON FUNCTION " + sig + " TO PUBLIC;RESET ROLE;", "role-window"},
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
