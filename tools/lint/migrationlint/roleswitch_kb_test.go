package main

import (
	"strings"
	"testing"
)

// F13-KB-01: the kb claim window is bound to module, version, name and phase.
func TestRoleSwitchKBFiles(t *testing.T) {
	const claim = "kb/20261214120300_kb_claim_scheduled_drafts.sql"
	fn := "CREATE OR REPLACE FUNCTION planning.claim_due_kb_publications(p_limit int) RETURNS int LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $f$ SELECT 1 $f$;"
	sig := "planning.claim_due_kb_publications(int)"
	win := "SET LOCAL ROLE draqen_definer;" + fn + "REVOKE ALL ON FUNCTION " + sig + " FROM PUBLIC;GRANT EXECUTE ON FUNCTION " + sig + " TO draqen_system;" + kbClaimComment + ";RESET ROLE;"
	cases := []struct{ name, file, sql, want string }{
		{"claim window", claim, win, ""},
		{"claim window in another file", "kb/20261214120301_kb_claim_scheduled_drafts.sql", win, "role-privilege,role-privilege"},
		{"another name, same version", "kb/20261214120300_other.sql", win, "role-privilege,role-privilege"},
		{"contract lookalike", "kb/20261214120300_kb_claim_scheduled_drafts.contract.sql", win, "role-privilege,role-privilege"},
		{"another module", "planning/20261214120300_kb_claim_scheduled_drafts.sql", win, "role-privilege,role-privilege"},
		{"another function as the definer", claim, strings.Replace(win, "claim_due_kb_publications(p_limit", "claim_other(p_limit", 1), "role-window"},
		{"other comment as the definer", claim, strings.Replace(win, "any status", "x", 1), "role-window"},
	}
	for _, c := range cases {
		if got := rules(lintTree(t, map[string]string{c.file: c.sql})); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
