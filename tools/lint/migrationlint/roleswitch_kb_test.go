package main

import "testing"

// F13-KB-01: the kb claim window and the kb_categories NO FORCE exception are bound to their file and statement.
func TestRoleSwitchKBFiles(t *testing.T) {
	const claim = "kb/20261214120300_kb_claim_scheduled_drafts.sql"
	const dedupe = "kb/20261214120000_kb_category_path_dedupe.sql"
	fn := "CREATE OR REPLACE FUNCTION planning.claim_due_kb_publications(p_limit int) RETURNS int LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ SELECT 1 $f$;"
	sig := "planning.claim_due_kb_publications(int)"
	win := "SET LOCAL ROLE draqen_definer;" + fn + "REVOKE ALL ON FUNCTION " + sig + " FROM PUBLIC;GRANT EXECUTE ON FUNCTION " + sig + " TO draqen_system;RESET ROLE;"
	noForce := "ALTER TABLE kb_categories NO FORCE ROW LEVEL SECURITY;"
	cases := []struct{ name, file, sql, want string }{
		{"claim window", claim, win, ""},
		{"claim window in another file", "kb/20261214120301_kb_claim_scheduled_drafts.sql", win, "role-privilege,role-privilege"},
		{"dedupe file lifts FORCE", dedupe, noForce, ""},
		{"dedupe file lifts FORCE of another table", dedupe, "ALTER TABLE kb_articles NO FORCE ROW LEVEL SECURITY;", "rls-disable"},
		{"dedupe file disables RLS", dedupe, "ALTER TABLE kb_categories DISABLE ROW LEVEL SECURITY;", "rls-disable"},
		{"other file lifts FORCE", "kb/20261214120100_other.sql", noForce, "rls-disable"},
	}
	for _, c := range cases {
		if got := rules(lintTree(t, map[string]string{c.file: c.sql})); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
