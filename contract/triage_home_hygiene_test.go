package contract

import (
	"strings"
	"testing"
)

func TestTriageHomeRedefinesNoSharedComponent(t *testing.T) {
	doc := load(t, "triage-home.yaml")
	comps, _ := doc["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	for _, name := range []string{"Problem", "PageInfo", "FilterAst", "IssueSummary"} {
		if _, bad := schemas[name]; bad {
			t.Errorf("schema %s is owned elsewhere: use the reference", name)
		}
	}
	for _, kind := range []string{"securitySchemes", "responses"} {
		if _, bad := comps[kind]; bad {
			t.Errorf("%s belong to _base.yaml and common.yaml", kind)
		}
	}
	if doc["x-draqen-stability"] != "designed" {
		t.Error("x-draqen-stability must be designed until the handlers exist")
	}
}

func triageHomeOps(t *testing.T) map[string]map[string]any {
	t.Helper()
	ops := map[string]map[string]any{}
	for p, item := range load(t, "triage-home.yaml")["paths"].(map[string]any) {
		for _, m := range httpMethods {
			if op, ok := item.(map[string]any)[m].(map[string]any); ok {
				ops[m+" "+p] = op
			}
		}
	}
	return ops
}

func TestTriageHomeOperationsCarryTheExtensions(t *testing.T) {
	for where, op := range triageHomeOps(t) {
		for _, k := range []string{"operationId", "tags", "x-permissions", "x-cost", "responses"} {
			if op[k] == nil {
				t.Errorf("%s: missing %s", where, k)
			}
		}
		if v, ok := op["x-entitlement"]; !ok || v == nil {
			t.Errorf("%s: x-entitlement must be a key", where)
		}
		perms, _ := op["x-permissions"].([]any)
		mode, has := op["x-permissions-mode"]
		if has && len(perms) < 2 {
			t.Errorf("%s: x-permissions-mode %v needs 2 or more atoms", where, mode)
		}
		if len(perms) > 1 && mode != "all" {
			t.Errorf("%s: %d atoms need x-permissions-mode all (owner decision A3), got %v", where, len(perms), mode)
		}
		if op["security"] != nil {
			t.Errorf("%s: fragment security belongs to _base.yaml", where)
		}
	}
}

// Every string a client can send is bounded (maxLength, enum, const or format) and every array has maxItems.
func TestTriageHomeRequestsAreBounded(t *testing.T) {
	doc := load(t, "triage-home.yaml")
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	seen := map[string]bool{}
	var walk func(where string, v any)
	walk = func(where string, v any) {
		m, ok := v.(map[string]any)
		if !ok {
			return
		}
		if ref, ok := m["$ref"].(string); ok {
			name := strings.TrimPrefix(ref, "#/components/schemas/")
			if s, local := schemas[name]; local && !seen[name] && strings.HasPrefix(ref, "#/") {
				seen[name] = true
				walk(name, s)
			}
			return
		}
		checkBounded(t, where, m)
		for k, c := range m {
			walkChildren(k, c, where, walk)
		}
	}
	for where, op := range triageHomeOps(t) {
		if rb, ok := op["requestBody"].(map[string]any); ok {
			walk(where, rb["content"].(map[string]any)["application/json"].(map[string]any)["schema"])
		}
		params, _ := op["parameters"].([]any)
		for _, q := range params {
			if pm := q.(map[string]any); pm["in"] != "header" && pm["schema"] != nil {
				walk(where+" ?"+pm["name"].(string), pm["schema"])
			}
		}
	}
	for name, s := range schemas {
		if !seen[name] {
			walk(name, s)
		}
	}
}

func checkBounded(t *testing.T, where string, m map[string]any) {
	t.Helper()
	if isStringSchema(m) && m["maxLength"] == nil && m["enum"] == nil && m["const"] == nil && m["format"] == nil {
		t.Errorf("%s: unbounded string", where)
	}
	if m["type"] == "array" && m["maxItems"] == nil {
		t.Errorf("%s: array without maxItems", where)
	}
	if m["type"] == "object" && m["additionalProperties"] == true && m["maxProperties"] == nil {
		t.Errorf("%s: open object without maxProperties", where)
	}
}

func walkChildren(k string, c any, where string, walk func(string, any)) {
	switch k {
	case "properties":
		for pk, pv := range c.(map[string]any) {
			walk(where+"."+pk, pv)
		}
	case "items", "additionalProperties":
		walk(where+"[]", c)
	case "oneOf", "allOf", "anyOf":
		for _, e := range c.([]any) {
			walk(where, e)
		}
	}
}

// Owner decision A3 (2026-12-11): the conditional atoms of the triage actions are listed with mode all.
func TestTriageHomeActionsListEveryAtom(t *testing.T) {
	want := map[string]int{"listTriageQueue": 2, "triageAccept": 5, "triageDecline": 2, "triageDuplicate": 3, "triageBatch": 7}
	ops := map[string]int{}
	for _, op := range triageHomeOps(t) {
		perms, _ := op["x-permissions"].([]any)
		if len(perms) > 1 {
			ops[op["operationId"].(string)] = len(perms)
		}
	}
	for id, n := range want {
		if ops[id] != n {
			t.Errorf("%s lists %d atoms, want %d", id, ops[id], n)
		}
	}
	if len(ops) != len(want) {
		t.Errorf("multi-atom operations %v, want %v", ops, want)
	}
}
