package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const designedTmpl = `openapi: 3.1.0
x-draqen-stability: designed
servers: [{url: /v1}]
paths:
  /things:
    get:
      operationId: listThings
      x-permissions: [PERM]
      x-entitlement: ENT
      COST
      parameters: [{name: first, in: query, schema: {type: integer}}]
      responses: {"200": {description: ok}}
`

const goodCost = "x-cost: {base: 1, per_item: 1, item_param: first}"

func designedProblems(t *testing.T, perm, ent, cost string) ([]string, []string) {
	t.Helper()
	r := strings.NewReplacer("PERM", perm, "ENT", ent, "COST", cost)
	f := filepath.Join(t.TempDir(), "t.yaml")
	if err := os.WriteFile(f, []byte(r.Replace(designedTmpl)), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Problems{}
	es := LoadWithDesigned([]string{f}, "/v1", p)
	cat, err := os.ReadFile(catalogueFile)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := checkCatalogue(es, cat)
	if err != nil {
		t.Fatal(err)
	}
	return p.Errors, bad
}

// The designed early return must not hide the checks the catalogue test and x-cost rules make on a built fragment.
func TestDesignedFragmentIsValidatedAgainstCatalogueAndCost(t *testing.T) {
	if errs, bad := designedProblems(t, "issue.read", "null", goodCost); len(errs)+len(bad) > 0 {
		t.Fatalf("a valid designed fragment must pass: %v %v", errs, bad)
	}
	cases := []struct{ name, perm, ent, cost, want string }{
		{"bogus atom", "issue.no_such_atom", "null", goodCost, `"issue.no_such_atom"`},
		{"bogus entitlement", "issue.read", "no_such_entitlement", goodCost, `"no_such_entitlement"`},
		{"missing x-cost", "issue.read", "null", "", "needs x-cost"},
		{"bad item_param", "issue.read", "null", "x-cost: {base: 1, per_item: 1, item_param: nope}", `item_param "nope"`},
		{"item_param without per_item", "issue.read", "null", "x-cost: {base: 1, item_param: first}", "needs per_item > 0"},
	}
	for _, c := range cases {
		errs, bad := designedProblems(t, c.perm, c.ent, c.cost)
		if all := strings.Join(append(errs, bad...), "\n"); !strings.Contains(all, c.want) {
			t.Errorf("%s: not caught, got %q", c.name, all)
		}
	}
}

func TestDesignedItemParamMayBeABodyProperty(t *testing.T) {
	doc := `openapi: 3.1.0
x-draqen-stability: designed
servers: [{url: /v1}]
paths:
  /things/query:
    post:
      operationId: queryThings
      x-permissions: [issue.read]
      x-entitlement: null
      x-cost: {base: 1, per_item: 1, item_param: ids}
      requestBody:
        content: {application/json: {schema: {$ref: '#/components/schemas/Q'}}}
      responses: {"200": {description: ok}}
components:
  schemas:
    Q: {type: object, properties: {ids: {type: array}}}
`
	f := filepath.Join(t.TempDir(), "t.yaml")
	if err := os.WriteFile(f, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &Problems{}
	LoadWithDesigned([]string{f}, "/v1", p)
	if len(p.Errors) > 0 {
		t.Fatal(p.Errors)
	}
	if err := os.WriteFile(f, []byte(strings.Replace(doc, "ids: {type", "other: {type", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	p = &Problems{}
	LoadWithDesigned([]string{f}, "/v1", p)
	if len(p.Errors) == 0 {
		t.Fatal("an item_param missing from the body schema must fail")
	}
}
