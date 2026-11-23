package main

import (
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/permissions.merged.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(b), "\n")
}

func TestBadFormats(t *testing.T) {
	lines := fixture(t)
	idx := func(prefix string) int {
		for i, l := range lines {
			if strings.HasPrefix(l, prefix) {
				return i
			}
		}
		t.Fatalf("fixture has no line %q", prefix)
		return 0
	}
	audit, scopes, grants, id := idx("    audit:"), idx("    scopes:"), idx("    grants:"), idx("  - id:")
	ent := idx("  - {\"key\"")
	mut := func(i int, repl string) []byte {
		c := append([]string(nil), lines...)
		c[i] = repl
		return []byte(strings.Join(c, "\n"))
	}
	cases := []struct {
		name string
		src  []byte
		line int
		msg  string
	}{
		{"unknown column", mut(audit, "    audt: \"log\""), audit + 1, "unknown column"},
		{"bad audit value", mut(audit, "    audit: \"loud\""), audit + 1, "unknown value loud"},
		{"bad scope", mut(scopes, "    scopes: [\"galaxy\"]"), scopes + 1, "unknown value galaxy"},
		{"scopes not a list", mut(scopes, "    scopes: \"team\""), scopes + 1, "unexpected format"},
		{"unknown role", mut(grants, "    grants: {\"ZZ\": \"A\"}"), grants + 1, "unknown role ZZ"},
		{"grants not a map", mut(grants, "    grants: [1]"), grants + 1, "unexpected format"},
		{"stray line", mut(audit, "   ???"), audit + 1, "unknown line format"},
		{"bad entitlement", mut(ent, "  - {\"key\": "), ent + 1, "bad entitlement row"},
		{"duplicate atom", []byte(strings.Join(append(append([]string(nil), lines...), lines[id:id+13]...), "\n")), 0, "duplicate atom"},
	}
	for _, c := range cases {
		_, err := parse("permissions.merged.yaml", c.src)
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.msg)
			continue
		}
		if pe := err.(*parseError); c.line != 0 && pe.Line != c.line {
			t.Errorf("%s: line = %d, want %d (%v)", c.name, pe.Line, c.line, err)
		}
	}
}

func TestParseFixture(t *testing.T) {
	c, err := parse("f", []byte(strings.Join(fixture(t), "\n")))
	if err != nil || len(c.Atoms) != 6 || len(c.Entitlements) != 3 {
		t.Fatalf("got %d atoms, %v", len(c.Atoms), err)
	}
	var dyn, inst, base bool
	for _, a := range c.Atoms {
		dyn, inst, base = dyn || a.Dynamic, inst || a.Instance, base || a.Baseline
	}
	if !dyn || !inst || !base || c.Atoms[0].Grants[0] != "A" {
		t.Fatal("optional flags or grants not decoded")
	}
}
