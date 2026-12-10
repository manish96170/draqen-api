package main

import "testing"

// The fourth definer window: lending and taking back EXECUTE of ops.partition_default_guard() in 20261210020400_partition_default_guards_late.sql, bound like the others.
func TestRoleSwitchLateGuardWindow(t *testing.T) {
	const f = "platform/20261210020400_partition_default_guards_late.sql"
	set, reset := "SET LOCAL ROLE draqen_definer;", "RESET ROLE;"
	lend := "GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;"
	back := "REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;"
	cases := []struct{ name, file, sql, want string }{
		{"lend and take back", f, set + lend + reset + set + back + reset, ""},
		{"another module", "n/20261210020400_partition_default_guards_late.sql", set + reset, "role-privilege,role-privilege"},
		{"contract lookalike", "platform/20261210020400_partition_default_guards_late.contract.sql", set + reset, "role-privilege,role-privilege"},
		{"another name", "platform/20261210020400_other.sql", set + reset, "role-privilege,role-privilege"},
		{"another version", "platform/20261210020401_partition_default_guards_late.sql", set + reset, "role-privilege,role-privilege"},
		{"another grantee", f, set + "GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO draqen_app;" + reset, "role-window"},
		{"grant option", f, set + lend[:len(lend)-1] + " WITH GRANT OPTION;" + reset, "role-window"},
		{"another function", f, set + "GRANT EXECUTE ON FUNCTION ops.raise_partition_default_used(text) TO SESSION_USER;" + reset, "role-window"},
		{"a function definition", f, set + "CREATE FUNCTION ops.x() RETURNS int LANGUAGE sql AS $f$ SELECT 1 $f$;" + reset, "role-window"},
		{"window never closed", f, set + lend, "role-window"},
	}
	for _, c := range cases {
		if got := rules(lintTree(t, map[string]string{c.file: c.sql})); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
