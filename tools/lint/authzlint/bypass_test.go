package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string) []string {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := run(root, "tools/lint/lint.allow")
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, f := range out {
		s = append(s, f.String())
	}
	return s
}

func wantRule(t *testing.T, got []string, rule string, n int) {
	t.Helper()
	c := 0
	for _, g := range got {
		if strings.Contains(g, ": "+rule+": ") {
			c++
		}
	}
	if c != n {
		t.Fatalf("rule %s: want %d findings, got %d in %q", rule, n, c, got)
	}
}

const h = "internal/issues/handler_get.go"

func TestM01HandlerWithoutAuthz(t *testing.T) {
	wantRule(t, fixture(t, map[string]string{h: "package issues\nfunc Get() {}\n"}), "handler-no-authz", 1)
}

func TestM01HandlerAccepted(t *testing.T) {
	ok := map[string]string{
		"internal/issues/handler_a.go": "package issues\nfunc A(a X) error { return a.Require(ctx, actor, \"issue.read\", sc, true) }\n",
		"internal/issues/handler_b.go": "package issues\nfunc B(a X) { d, _ := a.Can(ctx, actor, \"issue.read\", sc); _ = d }\n",
		"internal/issues/handler_c.go": "package issues\n//authz:public health probe\nfunc C() {}\n",
	}
	if got := fixture(t, ok); len(got) != 0 {
		t.Fatalf("unexpected: %q", got)
	}
}

func TestM01PublicNeedsReason(t *testing.T) {
	got := fixture(t, map[string]string{h: "package issues\n//authz:public\nfunc Get() {}\n"})
	wantRule(t, got, "handler-no-authz", 1)
}

func TestM01CommentMentionIsNotACheck(t *testing.T) {
	got := fixture(t, map[string]string{h: "package issues\n// calls Require and Can later\nfunc Get() {}\n"})
	wantRule(t, got, "handler-no-authz", 1)
}

func TestM02RuntimeAtom(t *testing.T) {
	src := "package issues\nfunc f(a authz.Authorizer, key string) { d, _ := a.Can(ctx, actor, key, sc); _ = d }\n"
	wantRule(t, fixture(t, map[string]string{"internal/issues/service_x.go": src}), "atom-const", 1)
}

func TestM02BlankAssignedRequire(t *testing.T) {
	src := "package issues\nfunc f(a authz.Authorizer) { _ = a.Require(ctx, actor, \"issue.read\", sc, true) }\n"
	wantRule(t, fixture(t, map[string]string{"internal/issues/service_x.go": src}), "result-dropped", 1)
}

func TestM02UnrelatedRequire(t *testing.T) {
	src := "package issues\nfunc f(cache Cache) { cache.Require(1, 2, 3, 4, 5) }\n"
	if got := fixture(t, map[string]string{"internal/issues/service_x.go": src}); len(got) != 0 {
		t.Fatalf("unrelated Require flagged: %q", got)
	}
}

func TestM02AliasedForge(t *testing.T) {
	src := "package issues\nimport az \"x/internal/platform/authz\"\nvar _ = az.Decision{Allow: true}\n"
	wantRule(t, fixture(t, map[string]string{"internal/issues/service_x.go": src}), "decision-forge", 1)
}

func TestM10UnkeyedLiteralNoPanic(t *testing.T) {
	src := "package issues\nvar _ = authz.Decision{true, \"\", nil, \"\", \"\"}\n"
	wantRule(t, fixture(t, map[string]string{"internal/issues/service_x.go": src}), "decision-forge", 1)
}
