package main

import "testing"

// The third definer window (F00-U119): the one grant on feature_flags_effective in 20260101000755_flags_system_read.sql, bound like the others.
func TestRoleSwitchU119Window(t *testing.T) {
	const f755 = "platform/20260101000755_flags_system_read.sql"
	set, reset := "SET LOCAL ROLE draqen_definer;", "RESET ROLE;"
	grant := "GRANT SELECT ON feature_flags_effective TO draqen_system;"
	cases := []struct{ name, file, sql, want string }{
		{"the window of U119", f755, set + grant + reset, ""},
		{"another module", "n/20260101000755_flags_system_read.sql", set + grant + reset, "role-privilege,role-privilege"},
		{"contract lookalike", "platform/20260101000755_flags_system_read.contract.sql", set + reset, "role-privilege,role-privilege"},
		{"another name", "platform/20260101000755_other.sql", set + reset, "role-privilege,role-privilege"},
		{"another version", "platform/20260101000756_flags_system_read.sql", set + reset, "role-privilege,role-privilege"},
		{"another grantee", f755, set + "GRANT SELECT ON feature_flags_effective TO draqen_app;" + reset, "role-window"},
		{"grant option", f755, set + "GRANT SELECT ON feature_flags_effective TO draqen_system WITH GRANT OPTION;" + reset, "role-window"},
		{"the base table", f755, set + "GRANT SELECT ON feature_flags TO draqen_system;" + reset, "role-window"},
		{"a write", f755, set + "GRANT UPDATE ON feature_flags_effective TO draqen_system;" + reset, "role-window"},
		{"a function definition", f755, set + "CREATE FUNCTION ops.x() RETURNS int LANGUAGE sql AS $f$ SELECT 1 $f$;" + reset, "role-window"},
		{"window never closed", f755, set + grant, "role-window"},
	}
	for _, c := range cases {
		if got := rules(lintTree(t, map[string]string{c.file: c.sql})); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
