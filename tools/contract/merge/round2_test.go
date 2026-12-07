package merge

import (
	"strings"
	"testing"
)

const tplItems = `  pathItems:
    Tpl:
      parameters: [{name: first, in: query, required: true, schema: {type: integer}}]
      get: {operationId: tplGet, tags: [t], responses: {"200": {description: ok}}}
`

func refPath(path string) string {
	return "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\npaths:\n  " + path + ": {$ref: '#/components/pathItems/Tpl'}\n"
}

func TestPathItemRefsEnterTheIndex(t *testing.T) {
	a := refPath("/x") + "components:\n" + tplItems
	out, err := render(t, map[string]string{"a.yaml": a})
	if err != nil {
		t.Fatal(err)
	}
	j := string(out[FileOperations])
	if !strings.Contains(j, `"operation_id": "tplGet"`) || !strings.Contains(j, `"path": "/x"`) || !strings.Contains(j, `"name": "first"`) {
		t.Fatal(j)
	}
	if !strings.Contains(string(out[FileOpenAPIYAML]), "$ref: '#/components/pathItems/Tpl'") {
		t.Fatal("the path lost its $ref")
	}
	wantCode(t, map[string]string{"a.yaml": a, "b.yaml": refPath("/y") + "components:\n" + tplItems},
		CodeComponentClash, "pathItems/Tpl")
	two := strings.Replace(a, "paths:\n", "paths:\n  /y: {$ref: '#/components/pathItems/Tpl'}\n", 1)
	wantCode(t, map[string]string{"a.yaml": two}, CodeOperationIDDup, "tplGet")
	wantCode(t, map[string]string{"a.yaml": strings.Replace(a, "tags: [t], ", "", 1)}, CodeTagsMissing, "/x get")
	wantCode(t, map[string]string{"a.yaml": strings.Replace(a, "get: {operationId: tplGet", "get: {x: 1, operationId: ''", 1)}, CodeOperationIDMissing, "/x get")
}

func TestPathItemRefChainsCyclesAndTargets(t *testing.T) {
	chain := refPath("/x") + "components:\n  pathItems:\n    Tpl: {$ref: '#/components/pathItems/Real'}\n    Real:\n      get: {operationId: realGet, tags: [t], responses: {\"200\": {description: ok}}}\n"
	out, err := render(t, map[string]string{"a.yaml": chain})
	if err != nil || !strings.Contains(string(out[FileOperations]), "realGet") {
		t.Fatalf("%v", err)
	}
	loop := refPath("/x") + "components:\n  pathItems:\n    Tpl: {$ref: '#/components/pathItems/Other'}\n    Other: {$ref: '#/components/pathItems/Tpl'}\n"
	wantCode(t, map[string]string{"a.yaml": loop}, CodeRefCycle, "a.yaml")
	wantCode(t, map[string]string{"a.yaml": strings.Replace(chain, "'#/components/pathItems/Tpl'", "'#/components/schemas/Tpl'", 1) + "  schemas:\n    Tpl: {}\n"},
		CodeRefUnsupported, "components.pathItems")
	hook := strings.Replace(chain, "paths:\n  /x:", "webhooks:\n  evt:", 1)
	out, err = render(t, map[string]string{"a.yaml": hook})
	if err != nil || !strings.Contains(string(out[FileOperations]), `"kind": "webhook"`) {
		t.Fatalf("%v", err)
	}
	inline := refPath("/x") + "  /y: {get: {operationId: other, tags: [t], responses: {\"200\": {description: ok}}}}\ncomponents:\n" + tplItems
	if _, err := render(t, map[string]string{"a.yaml": inline}); err != nil {
		t.Fatal(err)
	}
	mixed := strings.Replace(refPath("/x")+"components:\n"+tplItems, "'#/components/pathItems/Tpl'", "'#/components/pathItems/Tpl', get: {operationId: own, tags: [t], responses: {\"200\": {description: ok}}}", 1)
	wantCode(t, map[string]string{"a.yaml": mixed}, CodePathConflict, "$ref and operations")
}

func TestNestedParameterRefs(t *testing.T) {
	a := mod("/y", "get", "getY", tplItems)
	a = strings.Replace(a, "      responses:", "      parameters: [{$ref: '#/components/pathItems/Tpl/parameters/0'}, {$ref: '#/components/parameters/Alias'}]\n      responses:", 1)
	a += "  parameters:\n    Alias: {$ref: '#/components/pathItems/Tpl/parameters/0'}\n"
	out, err := render(t, map[string]string{"a.yaml": a})
	if err != nil {
		t.Fatal(err)
	}
	if j := string(out[FileOperations]); !strings.Contains(j, `"name": "first"`) || !strings.Contains(j, `"in": "query"`) || !strings.Contains(j, `"required": true`) {
		t.Fatal(j)
	}
}

func TestPublicReachabilityDecodesPointerSegments(t *testing.T) {
	a := mod("/x", "get", "getA", "  schemas:\n    Foo: {type: object}\n    A/B: {type: object}\n    Orphan: {type: object}\n")
	a = strings.Replace(a, "      responses:\n", "      responses:\n        \"200\": {description: ok, content: {application/json: {schema: {allOf: [{$ref: '#/components/schemas/%46oo'}, {$ref: '#/components/schemas/A~1B'}]}}}}\n", 1)
	out, err := render(t, map[string]string{"a.yaml": a})
	if err != nil {
		t.Fatal(err)
	}
	pub := string(out[FilePublicYAML])
	if !strings.Contains(pub, "Foo:") || !strings.Contains(pub, "A/B:") || strings.Contains(pub, "Orphan") {
		t.Fatal(pub)
	}
}

func TestAnyResolvingLocalPointerAndPrunedTargets(t *testing.T) {
	use := "  responses:\n    Same: {$ref: '#/paths/~1x/get/responses/404'}\n"
	b := mod("/y", "get", "getB", use)
	b = strings.Replace(b, `"404": {$ref: 'common.yaml#/components/responses/NotFound'}`, `"404": {$ref: '#/components/responses/Same'}`, 1)
	out, err := render(t, map[string]string{"a.yaml": mod("/x", "get", "getA", ""), "b.yaml": b})
	if err != nil || !strings.Contains(string(out[FilePublicYAML]), "getA") {
		t.Fatalf("%v", err)
	}
	_, err = render(t, map[string]string{"a.yaml": internalize(mod("/x", "get", "getA", "")), "b.yaml": b})
	if err == nil || !strings.Contains(err.Error(), CodeRefDangling) || !strings.Contains(err.Error(), "public") {
		t.Fatalf("a pruned target must fail the public file: %v", err)
	}
	wantCode(t, map[string]string{"a.yaml": mod("/x", "get", "getA", ""), "b.yaml": strings.Replace(b, "responses/404'}\n", "responses/500'}\n", 1)},
		CodeRefDangling, "responses/500")
}
