package contract

import (
	"strings"
	"testing"
)

func TestViewsSearchRedefinesNoSharedComponent(t *testing.T) {
	doc := load(t, "views-search.yaml")
	comps, _ := doc["components"].(map[string]any)
	schemas, _ := comps["schemas"].(map[string]any)
	for _, name := range []string{"Problem", "PageInfo", "FilterAst"} {
		if _, bad := schemas[name]; bad {
			t.Errorf("schema %s is owned by common.yaml: use the reference", name)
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
	if _, ok := load(t, "common.yaml")["components"].(map[string]any)["schemas"].(map[string]any)["FilterAst"]; !ok {
		t.Error("common.yaml has no FilterAst")
	}
}

// Every string a client can send is bounded: a maxLength, an enum, a const or a format that bounds it; every array has maxItems.
func TestViewsSearchRequestsAreBounded(t *testing.T) {
	doc := load(t, "views-search.yaml")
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
		if isStringSchema(m) && m["maxLength"] == nil && m["enum"] == nil && m["const"] == nil && m["format"] == nil {
			t.Errorf("%s: unbounded string in a request", where)
		}
		if m["type"] == "array" && m["maxItems"] == nil {
			t.Errorf("%s: array without maxItems", where)
		}
		for k, c := range m {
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
	}
	for p, item := range doc["paths"].(map[string]any) {
		pm := item.(map[string]any)
		for _, m := range httpMethods {
			op, ok := pm[m].(map[string]any)
			if !ok {
				continue
			}
			if rb, ok := op["requestBody"].(map[string]any); ok {
				walk(m+" "+p, rb["content"].(map[string]any)["application/json"].(map[string]any)["schema"])
			}
			params, _ := op["parameters"].([]any)
			for _, q := range params {
				if pm := q.(map[string]any); pm["in"] == "query" && pm["schema"] != nil {
					walk(m+" "+p+" ?"+pm["name"].(string), pm["schema"])
				}
			}
		}
	}
}

// Owner decision A3 (2026-12-11): every atom an operation can need is listed, with mode all, and no operation of the fragment is ANY-of.
func TestViewsSearchMultiAtomOperationsDeclareTheMode(t *testing.T) {
	doc := load(t, "views-search.yaml")
	want := map[string]int{
		"suggestFilterValues": 4, "search": 9, "commandMenuSearch": 9, "createView": 2, "updateView": 2, "runView": 4,
		"setViewShares": 2, "createViewShareLink": 2, "setViewOwner": 2, "duplicateView": 2, "pinView": 2, "unpinView": 2,
	}
	got := map[string]int{}
	for _, item := range doc["paths"].(map[string]any) {
		for _, m := range httpMethods {
			op, ok := item.(map[string]any)[m].(map[string]any)
			if !ok {
				continue
			}
			perms, _ := op["x-permissions"].([]any)
			if len(perms) > 1 {
				got[op["operationId"].(string)] = len(perms)
				if op["x-permissions-mode"] != "all" {
					t.Errorf("%v: multi-atom operation must declare x-permissions-mode all", op["operationId"])
				}
			}
		}
	}
	for id, n := range want {
		if got[id] != n {
			t.Errorf("%s lists %d atoms, want %d", id, got[id], n)
		}
	}
	for id := range got {
		if _, ok := want[id]; !ok {
			t.Errorf("%s: multi-atom operation without a recorded reading", id)
		}
	}
}
