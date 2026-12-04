package main

import "testing"

func TestShadowedBindingDoesNotCountAsUse(t *testing.T) {
	src := "package issues\nvar result string\nfunc List(c C) string {\n\tresult, _ = c.Compose(1, 2, 3)\n\t{ result := 42; _ = result }\n\treturn \"SELECT * FROM issues\"\n}\n"
	if got, _ := fixture(t, map[string]string{reg: regYAML, repo: src}, true); len(got) != 1 {
		t.Fatalf("shadowed identifier suppressed the finding: %q", got)
	}
}

func TestComposeResultNeverReadIsRejected(t *testing.T) {
	cases := map[string]string{
		"write before compose": "result = \"unused\"\n\tresult, _ = c.Compose(1, 2, 3)\n\treturn \"SELECT * FROM issues\"",
		"overwritten":          "v, _ := c.Compose(1, 2, 3)\n\tv = \"x\"\n\t_ = v\n\treturn \"SELECT * FROM issues\"",
		"only written again":   "v, _ := c.Compose(1, 2, 3)\n\tv, _ = c.Compose(1, 2, 3)\n\treturn \"SELECT * FROM issues\"",
	}
	for name, body := range cases {
		src := "package issues\nvar result string\nfunc List(c C) string {\n\t" + body + "\n}\n"
		if got, _ := fixture(t, map[string]string{reg: regYAML, repo: src}, true); len(got) != 1 {
			t.Errorf("%s: unread Compose result suppressed the finding: %q", name, got)
		}
	}
}

func TestComposeResultReadAfterwardsIsAccepted(t *testing.T) {
	src := "package issues\nfunc List(c C) string {\n\tv, _ := c.Compose(1, 2, 3)\n\tv = v + \"x\"\n\treturn \"SELECT * FROM issues WHERE \" + v\n}\n"
	if got, _ := fixture(t, map[string]string{reg: regYAML, repo: src}, true); len(got) != 0 {
		t.Fatalf("%q", got)
	}
}
