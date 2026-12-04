package main

import "testing"

// The second definer window (F00-U85): ops.claim_consumer_inbox in 20260101000650_consumer_inbox_window.sql, bound like the U66 window.
func TestRoleSwitchU85Window(t *testing.T) {
	const f650 = "platform/20260101000650_consumer_inbox_window.sql"
	fn := func(name, args string) string {
		return "CREATE OR REPLACE FUNCTION " + name + args + " RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ SELECT true $f$;"
	}
	const sig = "ops.claim_consumer_inbox(text, uuid)"
	def := fn("ops.claim_consumer_inbox", "(p_consumer text, p_event uuid)")
	revoke := "REVOKE ALL ON FUNCTION " + sig + " FROM PUBLIC;"
	grant := "GRANT EXECUTE ON FUNCTION " + sig + " TO draqen_app;"
	set, reset := "SET LOCAL ROLE draqen_definer;", "RESET ROLE;"
	cases := []struct{ name, file, sql, want string }{
		{"the window of U85", f650, set + def + revoke + grant + reset, ""},
		{"another module, same version", "n/20260101000650_consumer_inbox_window.sql", set + reset, "role-privilege,role-privilege"},
		{"contract lookalike", "platform/20260101000650_consumer_inbox_window.contract.sql", set + reset, "role-privilege,role-privilege"},
		{"same module, another name", "platform/20260101000650_other.sql", set + reset, "role-privilege,role-privilege"},
		{"another version, same name", "platform/20260101000651_consumer_inbox_window.sql", set + reset, "role-privilege,role-privilege"},
		{"the U66 file cannot define the claim", "platform/20260101000610_authz_epochs.sql", set + def + reset, "role-window"},
		{"the U85 file cannot define set_context", f650, set + ctxFn("app.set_context", ctxSig, "app.workspace_id", "true") + reset, "function-body,role-window,role-window"},
		{"overload with other arguments", f650, set + fn("ops.claim_consumer_inbox", "(p_consumer text)") + reset, "role-window"},
		{"another function as the definer", f650, set + fn("ops.other", "(p_consumer text, p_event uuid)") + reset, "role-window"},
		{"extra grantee", f650, set + "GRANT EXECUTE ON FUNCTION " + sig + " TO draqen_app, draqen_system;" + reset, "role-window"},
		{"grant to public", f650, set + "GRANT EXECUTE ON FUNCTION " + sig + " TO PUBLIC;" + reset, "role-window"},
		{"grant option", f650, set + "GRANT EXECUTE ON FUNCTION " + sig + " TO draqen_app WITH GRANT OPTION;" + reset, "role-window"},
		{"table access as the definer", f650, set + def + "CREATE TABLE zz (id int);" + reset, "role-window"},
		{"window never closed", f650, set + def, "role-window"},
		{"session scope", f650, "SET ROLE draqen_definer;" + def + reset, "role-privilege,role-privilege"},
		{"another role", f650, "SET LOCAL ROLE draqen_owner;" + def + reset, "role-privilege,role-privilege"},
	}
	for _, c := range cases {
		if got := rules(lintTree(t, map[string]string{c.file: c.sql})); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
