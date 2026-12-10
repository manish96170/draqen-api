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

// The same lend and take back in the issue_events file of module issues (F04-U50): bound to module, version, name and phase, and to exactly the two statements.
func TestRoleSwitchIssueEventsGuardWindow(t *testing.T) {
	const f = "issues/20261210060600_issue_events.sql"
	set, reset := "SET LOCAL ROLE draqen_definer;", "RESET ROLE;"
	lend := "GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;"
	back := "REVOKE EXECUTE ON FUNCTION ops.partition_default_guard() FROM SESSION_USER;"
	cases := []struct{ name, file, sql, want string }{
		{"lend and take back", f, set + lend + reset + set + back + reset, ""},
		{"the same statements in another issues file", "issues/20261210060700_other.sql", set + lend + reset, "role-privilege,role-privilege"},
		{"another module with the same name", "identity/20261210060600_issue_events.sql", set + lend + reset, "role-privilege,role-privilege"},
		{"another version", "issues/20261210060601_issue_events.sql", set + lend + reset, "role-privilege,role-privilege"},
		{"another name", "issues/20261210060600_events.sql", set + lend + reset, "role-privilege,role-privilege"},
		{"contract lookalike", "issues/20261210060600_issue_events.contract.sql", set + lend + reset, "role-privilege,role-privilege"},
		{"an extra grant inside the window", f, set + lend + "GRANT SELECT ON issue_events TO draqen_app;" + reset, "role-window"},
		{"another grantee", f, set + "GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO draqen_app;" + reset, "role-window"},
		{"window never closed", f, set + lend, "role-window"},
	}
	for _, c := range cases {
		if got := rules(lintTree(t, map[string]string{c.file: c.sql})); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// F10-92: the five files that attach the guard to the DEFAULT partitions of their partitioned tables, bound to module, version and name.
func TestRoleSwitchPlanningGuardWindows(t *testing.T) {
	set, reset := "SET LOCAL ROLE draqen_definer;", "RESET ROLE;"
	lend := "GRANT EXECUTE ON FUNCTION ops.partition_default_guard() TO SESSION_USER;"
	ok := []string{"planning/20261210120400_planning_events.sql", "dashboards/20261210120000_dashboards.sql", "analytics/20261210120000_rollups.sql", "collab/20261210120000_collab.sql", "kb/20261210120200_kb_feedback_stats.sql"}
	bad := []string{"planning/20261210120000_planning_events.sql", "kb/20261210120000_kb_feedback_stats.sql", "planning/20261210120400_other.sql", "issues/20261210120000_documents.sql"}
	for _, f := range ok {
		if got := rules(lintTree(t, map[string]string{f: set + lend + reset})); got != "" {
			t.Errorf("%s: got %q, want none", f, got)
		}
	}
	for _, f := range bad {
		if got := rules(lintTree(t, map[string]string{f: set + lend + reset})); got != "role-privilege,role-privilege" {
			t.Errorf("%s: got %q, want the role switch refused", f, got)
		}
	}
}
