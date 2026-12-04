package main

import (
	"strings"
	"testing"
)

// The U66 role window (merged-tree interaction with F00-U59): only SET LOCAL ROLE draqen_definer ... RESET ROLE is recognised, and
// only inside it does CREATE FUNCTION imply the definer as owner.
func TestRoleWindow(t *testing.T) {
	fn := "CREATE FUNCTION ops.win() RETURNS int LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$ SELECT 1 $$;\n"
	cases := map[string]struct {
		sql, want string
		owner     bool
	}{
		"inside the window":   {"SET LOCAL ROLE draqen_definer;\n" + fn + "RESET ROLE;\n", "", false},
		"after RESET ROLE":    {"SET LOCAL ROLE draqen_definer;\nRESET ROLE;\n" + fn, "", true},
		"no window":           {fn, "", true},
		"another role":        {"SET LOCAL ROLE draqen_app;\n" + fn, "not recognised", false},
		"session role switch": {"SET ROLE draqen_definer;\n" + fn, "not recognised", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := lint(repoPlus(t, map[string]string{extraFile: mhead + c.sql}))
			if c.want != "" {
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("want a tool error containing %q, got %v", c.want, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := ruleSet(res.Findings)["owner"]; got != c.owner {
				t.Fatalf("owner finding = %v, want %v (%q)", got, c.owner, rules(res.Findings))
			}
		})
	}
}
