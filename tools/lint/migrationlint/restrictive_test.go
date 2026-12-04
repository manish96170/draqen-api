package main

import "testing"

// F00-U65: a RESTRICTIVE policy only narrows what the permissive tenant policy allows, so it may differ from the DEC-1 form; it never replaces it.
func TestRestrictivePolicy(t *testing.T) {
	const by = "CREATE POLICY u ON parents AS RESTRICTIVE FOR ALL TO draqen_app USING (user_id = nullif(current_setting('app.user_id', true), '')::uuid);"
	cases := map[string]struct{ sql, want string }{
		"restrictive per-user policy next to the tenant policy": {goodParent + by, ""},
		"restrictive for every role":                            {goodParent + "CREATE POLICY u ON parents AS RESTRICTIVE USING (true);", ""},
		"restrictive alone is not the tenant policy":            {goodParent[:indexPolicy(goodParent)] + by, "tenant-policy"},
		"restrictive with the DEC-1 form alone":                 {goodParent[:indexPolicy(goodParent)] + "CREATE POLICY tenant ON parents AS RESTRICTIVE USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid);", "tenant-policy"},
		"permissive with another expression is still refused":   {goodParent + "CREATE POLICY u ON parents AS PERMISSIVE USING (user_id IS NOT NULL);", "tenant-policy-form"},
		"default (permissive) with another expression":          {goodParent + "CREATE POLICY u ON parents USING (user_id IS NOT NULL);", "tenant-policy-form"},
	}
	for name, c := range cases {
		if got := tenant(t, c.sql); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func indexPolicy(s string) int {
	for i := range s {
		if len(s)-i >= 13 && s[i:i+13] == "CREATE POLICY" {
			return i
		}
	}
	return len(s)
}
