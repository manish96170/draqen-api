package main

import "testing"

const (
	vt = "pkg-var-tenant"
	tw = "tenant-write"
	pw = "pkg-var-written"
	tb = "tier-branch"
)

func TestTenantCapableVariables(t *testing.T) {
	runCases(t, []tcase{
		{"workspace name", `var currentWorkspace string`, []string{vt}},
		{"tenant name in group", "var (\n\tok = 1\n\ttenantID string\n)", []string{vt}},
		{"multi-name spec", `var a, actorID string`, []string{vt}},
		{"camel and snake words", "var (\n\tlast_user int\n\tmemberCache = 1\n)", []string{vt, vt}},
		{"any in a map", `var memo = map[string]any{}`, []string{vt}},
		{"empty interface", `var memo2 = map[string]interface{}{}`, []string{vt}},
		{"context type", `var last context.Context`, []string{vt}},
		{"http request", `var r *http.Request`, []string{vt}},
		{"uuid value", `var id uuid.UUID`, []string{vt}},
		{"sync pool", `var bufs sync.Pool`, []string{vt}},
		{"sync map", `var m sync.Map`, []string{vt}},
		{"atomic value", `var v atomic.Value`, []string{vt}},
		{"reqctx type", `var a reqctx.Actor`, []string{vt}},
		{"struct with tenant field", `var s = struct{ ws string }{}`, []string{vt}},
		{"make of tenant map", `var seen = make(map[string]*sessionState)`, []string{vt}},
		{"alias import of http", "package svc\nimport h \"net/http\"\nvar r *h.Request\n", []string{vt}},
		{"alias import of context", "package svc\nimport c \"context\"\nvar x c.Context\n", []string{vt}},
		{"dot import of context", "package svc\nimport . \"context\"\nvar x Context\n", []string{vt}},
		{"initializer type", `var x = &reqctx.RequestContext{}`, []string{vt}},
		{"written lookup table", "var memberTypes = map[string]bool{\"a\": true}\nfunc add(k string) { memberTypes[k] = true }", []string{vt, tw}},
	})
}

func TestImmutableVariablesPass(t *testing.T) {
	runCases(t, []tcase{
		{"sentinel errors", `var ErrWorkspaceGone = errors.New("x")`, nil},
		{"fmt errors", "package svc\nimport \"fmt\"\nvar ErrUserGone = fmt.Errorf(\"x\")\n", nil},
		{"error struct", "type Error struct{}\nvar ErrNotMember = &Error{}", nil},
		{"error struct not named Err", "type Error struct{}\nvar memberStore = &Error{}", []string{vt}},
		{"regexp", "package svc\nimport \"regexp\"\nvar userRE = regexp.MustCompile(`x`)\n", nil},
		{"interface assertion", `var _ http.Handler = (*h)(nil)`, nil},
		{"static lookup table", `var memberTypes = map[string]bool{"internal": true, "guest": true}`, nil},
		{"static table with consts", "const A = 1\nvar actorKinds = []int{A, 2}", nil},
		{"static nested table", `var sessionKinds = map[string][]string{"a": {"b"}}`, nil},
		{"non-tenant mutable", `var counter atomic.Int64`, nil},
		{"non-tenant config", `var cfg Config`, nil},
		{"constants", `const workspaceHeader = "X-WS"`, nil},
		{"words inside other words", `var Frontier, requester2 = 1, 2`, nil},
	})
}

func TestTierBranching(t *testing.T) {
	runCases(t, []tcase{
		{"if on tier", `func f(tier string) bool { return tier == "dedicated" }`, []string{tb}},
		{"not equal", `func f(p P) bool { return "x" != p.Tier }`, []string{tb}},
		{"switch on tier", `func f(p P) { switch p.Tier { case "a": } }`, []string{tb}},
		{"tier method", `func f(p P) bool { return p.Tier() == "a" }`, []string{tb}},
		{"compound name", `func f(placementTier string) bool { return placementTier == "a" }`, []string{tb}},
		{"not a tier", `func f(frontier, tiering int) bool { return frontier == tiering }`, nil},
	})
	got, _ := scan(t, map[string]string{"internal/platform/db/x.go": "package db\nfunc f(tier string) bool { return tier == \"a\" }\n"})
	if len(got) != 0 {
		t.Fatalf("platform/db may branch on tier: %q", got)
	}
}
