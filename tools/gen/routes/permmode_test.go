package main

import (
	"os"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

// permTmpl has no x-permissions of its own: every case supplies its extension lines.
const permTmpl = `openapi: 3.1.0
servers: [{url: /v1}]
paths:
  /things/{id}:
    post:
      operationId: makeThing
      x-entitlement: null
      BODY
      responses: {"200": {description: ok}}
`

func parsePerm(t *testing.T, body string) (Entry, *Problems) {
	t.Helper()
	p := &Problems{}
	es := parseDoc("t.yaml", []byte(strings.Replace(permTmpl, "BODY", body, 1)), "/v1", p)
	if len(es) != 1 {
		return Entry{}, p
	}
	return es[0], p
}

func problemsOf(t *testing.T, body string) []string {
	t.Helper()
	_, p := parsePerm(t, body)
	return p.Errors
}

func TestPermissionsModeAcceptedAndDefaulted(t *testing.T) {
	for body, want := range map[string]string{
		"x-permissions: [a.read, b.read]":                                "all",
		"x-permissions: [a.read, b.read]\n      x-permissions-mode: any": "any",
		"x-permissions: [a.read, b.read]\n      x-permissions-mode: all": "all",
		"x-permissions: [a.read]":                                        "",
	} {
		e, p := parsePerm(t, body)
		if len(p.Errors) > 0 {
			t.Fatalf("%q: %v", body, p.Errors)
		}
		if e.Meta.PermissionsMode != want {
			t.Errorf("%q: mode %q, want %q", body, e.Meta.PermissionsMode, want)
		}
		if len(e.Route.Permissions) == 0 {
			t.Errorf("%q: permissions lost", body)
		}
	}
}

func TestPermissionsModeMutations(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"mode on a single atom":   {"x-permissions: [a.read]\n      x-permissions-mode: any", "needs 2 or more atoms"},
		"invalid mode value":      {"x-permissions: [a.read, b.read]\n      x-permissions-mode: either", "any|all"},
		"mode not a string":       {"x-permissions: [a.read, b.read]\n      x-permissions-mode: true", "any|all"},
		"authenticated mixed":     {"x-permissions: [authenticated, a.read]", `"authenticated" must be the only entry`},
		"none mixed":              {"x-auth: public\n      x-permissions: [none, a.read]", `"none" must be the only entry`},
		"none on a bearer op":     {"x-permissions: [none]", "[none] needs x-auth: public"},
		"none on a signed op":     {"x-auth: signed\n      x-permissions: [none]", "[none] needs x-auth: public"},
		"authenticated on public": {"x-auth: public\n      x-permissions: [authenticated]", "[authenticated] needs x-auth: bearer"},
	} {
		if bad := problemsOf(t, tc.body); !hasMsg(bad, tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, bad)
		}
	}
}

func TestSpecialPermissionValuesAccepted(t *testing.T) {
	for _, body := range []string{
		"x-auth: public\n      x-permissions: [none]",
		"security: []\n      x-permissions: [none]",
		"x-permissions: [authenticated]",
	} {
		if bad := problemsOf(t, body); len(bad) > 0 {
			t.Errorf("%q: %v", body, bad)
		}
	}
}

func TestCatalogueCheckValidatesEveryAtom(t *testing.T) {
	cat, err := os.ReadFile(catalogueFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, pos := range []int{0, 1, 2} {
		atoms := []string{"issue.read", "issue.update", "issue.delete"}
		atoms[pos] = "issue.no_such_atom"
		es := []Entry{{Route: routeWithPerms(atoms), Meta: Meta{OperationID: "op"}}}
		bad, err := checkCatalogue(es, cat)
		if err != nil || !hasMsg(bad, `"issue.no_such_atom"`) || len(bad) != 1 {
			t.Errorf("atom at %d: %v %v", pos, bad, err)
		}
	}
	ok := []Entry{{Route: routeWithPerms([]string{"authenticated"}), Meta: Meta{OperationID: "op"}}}
	if bad, _ := checkCatalogue(ok, cat); len(bad) > 0 {
		t.Errorf("[authenticated] is a finding: %v", bad)
	}
}

func routeWithPerms(atoms []string) router.Route { return router.Route{Permissions: atoms} }
