package main

import "testing"

func TestShadowedBindingDoesNotCountAsUse(t *testing.T) {
	src := "package issues\nvar result string\nfunc List(c C) string {\n\tresult, _ = c.Compose(1, 2, 3)\n\t{ result := 42; _ = result }\n\treturn \"SELECT * FROM issues\"\n}\n"
	if got, _ := fixture(t, map[string]string{reg: regYAML, repo: src}, true); len(got) != 1 {
		t.Fatalf("shadowed identifier suppressed the finding: %q", got)
	}
}
