package contract

import (
	"strings"
	"testing"
)

// planningFragment is the designed fragment; planningVersionsFragment holds the six version operations built by F11-11 and planningCyclesFragment the
// cycle operations built by F11-02 (no designed marker).
const (
	planningFragment         = "planning-cycles-releases.yaml"
	planningVersionsFragment = "planning-versions.yaml"
	planningCyclesFragment   = "planning-cycles.yaml"
)

var planningFragments = []string{planningFragment, planningVersionsFragment, planningCyclesFragment}

func TestPlanningRedefinesNoSharedComponent(t *testing.T) {
	for _, file := range planningFragments {
		doc := load(t, file)
		comps, _ := doc["components"].(map[string]any)
		schemas, _ := comps["schemas"].(map[string]any)
		for _, name := range []string{"Problem", "PageInfo", "FilterAst", "Version", "VersionPage", "JobRef", "RichText", "PublishRequest", "PublishResult"} {
			if _, bad := schemas[name]; bad {
				t.Errorf("%s: schema %s is owned elsewhere: use the reference or the renamed component", file, name)
			}
		}
		for _, kind := range []string{"securitySchemes", "responses", "parameters"} {
			if _, bad := comps[kind]; bad {
				t.Errorf("%s: %s belong to _base.yaml and common.yaml", file, kind)
			}
		}
	}
	if load(t, planningFragment)["x-draqen-stability"] != "designed" {
		t.Error("x-draqen-stability must be designed until the handlers exist")
	}
	if load(t, planningVersionsFragment)["x-draqen-stability"] != nil {
		t.Error("planning-versions.yaml has handlers: it carries no designed marker")
	}
	if load(t, planningCyclesFragment)["x-draqen-stability"] != nil {
		t.Error("planning-cycles.yaml has handlers: it carries no designed marker")
	}
}

func planningOps(t *testing.T) map[string]map[string]any {
	t.Helper()
	ops := map[string]map[string]any{}
	for _, file := range planningFragments {
		for p, item := range load(t, file)["paths"].(map[string]any) {
			for _, m := range httpMethods {
				if op, ok := item.(map[string]any)[m].(map[string]any); ok {
					ops[m+" "+p] = op
				}
			}
		}
	}
	return ops
}

func TestPlanningOperationsCarryTheExtensions(t *testing.T) {
	ops := planningOps(t)
	if len(ops) != 33 {
		t.Errorf("operations %d, want 33", len(ops))
	}
	for where, op := range ops {
		for _, k := range []string{"operationId", "tags", "x-permissions", "x-cost", "responses"} {
			if op[k] == nil {
				t.Errorf("%s: missing %s", where, k)
			}
		}
		if v, ok := op["x-entitlement"]; !ok || v == nil {
			t.Errorf("%s: x-entitlement must be a key", where)
		}
		if perms, _ := op["x-permissions"].([]any); len(perms) < 2 && op["x-permissions-mode"] != nil {
			t.Errorf("%s: x-permissions-mode needs 2 or more atoms", where)
		}
		if op["security"] != nil {
			t.Errorf("%s: fragment security belongs to _base.yaml", where)
		}
		for code, r := range op["responses"].(map[string]any) {
			if ref, _ := r.(map[string]any)["$ref"].(string); strings.Contains(ref, "Problem") && !strings.HasPrefix(ref, "common.yaml#") {
				t.Errorf("%s %s: local Problem", where, code)
			}
		}
	}
}

// Every string a client can send is bounded (maxLength, enum, const or format) and every array has maxItems.
func TestPlanningRequestsAreBounded(t *testing.T) {
	for _, file := range planningFragments {
		schemas := load(t, file)["components"].(map[string]any)["schemas"].(map[string]any)
		for name, s := range schemas {
			planningWalk(t, name, s)
		}
	}
	for where, op := range planningOps(t) {
		params, _ := op["parameters"].([]any)
		for _, q := range params {
			if pm := q.(map[string]any); pm["in"] == "query" && pm["schema"] != nil {
				planningWalk(t, where+" ?"+pm["name"].(string), pm["schema"])
			}
		}
	}
}

func planningWalk(t *testing.T, where string, v any) {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	if isStringSchema(m) && m["maxLength"] == nil && m["enum"] == nil && m["const"] == nil && m["format"] == nil {
		t.Errorf("%s: unbounded string", where)
	}
	if m["type"] == "array" && m["maxItems"] == nil {
		t.Errorf("%s: array without maxItems", where)
	}
	if m["type"] == "object" && m["additionalProperties"] != nil && m["maxProperties"] == nil {
		t.Errorf("%s: open object without maxProperties", where)
	}
	if props, ok := m["properties"].(map[string]any); ok {
		for k, c := range props {
			planningWalk(t, where+"."+k, c)
		}
	}
	for _, k := range []string{"items", "additionalProperties"} {
		planningWalk(t, where+"[]", m[k])
	}
}
