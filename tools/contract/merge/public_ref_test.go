package merge

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const refDoc = `openapi: 3.1.0
info: {title: T, version: 1.0.0}
paths:
  /pub:
    $ref: '#/components/pathItems/Shared'
    post:
      operationId: sibPost
      x-internal: true
      responses: {"200": {description: ok}}
  /priv:
    $ref: '#/components/pathItems/Shared'
  /chain:
    $ref: '#/components/pathItems/Alias'
  /onlyinternal:
    $ref: '#/components/pathItems/Hidden'
  /cb:
    get:
      operationId: withCallback
      responses: {"200": {description: ok}}
      callbacks:
        ev:
          '{$request.body#/url}':
            $ref: '#/components/pathItems/Shared'
webhooks:
  hook:
    $ref: '#/components/pathItems/Shared'
components:
  pathItems:
    Shared:
      get:
        operationId: sharedGet
        callbacks:
          c:
            x:
              post: {operationId: cbInternal, x-internal: true, responses: {"200": {description: ok}}}
        responses: {"200": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/PubSchema'}}}}}
      delete:
        operationId: sharedInternalDelete
        x-internal: true
        responses: {"200": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/LeakSchema'}}}}}
    Alias:
      $ref: '#/components/pathItems/Shared'
    Hidden:
      get: {operationId: hiddenGet, x-internal: true, responses: {"200": {description: ok}}}
  schemas:
    PubSchema: {type: object}
    LeakSchema: {type: object}
`

func publicOf(t *testing.T, src string) (map[string]any, error) {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	return Public(doc)
}

func publicText(t *testing.T, src string) string {
	t.Helper()
	pub, err := publicOf(t, src)
	if err != nil {
		t.Fatal(err)
	}
	b, err := YAML(pub)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPublicNeverLeaksInternalOperationsThroughRefPathItems(t *testing.T) {
	out := publicText(t, refDoc)
	for _, leak := range []string{"sharedInternalDelete", "sibPost", "cbInternal", "hiddenGet", "LeakSchema", "/onlyinternal"} {
		if strings.Contains(out, leak) {
			t.Fatalf("public view leaks %s:\n%s", leak, out)
		}
	}
	for _, want := range []string{"/pub:", "/priv:", "/chain:", "sharedGet", "PubSchema", "withCallback", "hook:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("public view lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "$ref: '#/components/pathItems/") {
		t.Fatalf("path item refs were not resolved:\n%s", out)
	}
}

func TestPublicRefPathItemIsDeterministicAndKeepsInput(t *testing.T) {
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(refDoc), &doc); err != nil {
		t.Fatal(err)
	}
	before, _ := YAML(doc)
	first, _ := Public(doc)
	a, _ := YAML(first)
	for range 5 {
		again, _ := Public(doc)
		if b, _ := YAML(again); string(a) != string(b) {
			t.Fatal("public output is not deterministic")
		}
	}
	if after, _ := YAML(doc); string(before) != string(after) {
		t.Fatal("Public changed its input")
	}
	if !strings.Contains(string(before), "sharedInternalDelete") || !strings.Contains(string(before), "cbInternal") {
		t.Fatal("input lost the internal operation")
	}
}

func TestPublicComponentCallbacksWithRefItems(t *testing.T) {
	src := strings.Replace(refDoc, "  schemas:", "  callbacks:\n    Cb:\n      x:\n        $ref: '#/components/pathItems/Shared'\n  schemas:", 1)
	src = strings.Replace(src, "      responses: {\"200\": {description: ok}}\n      callbacks:\n        ev:", "      responses: {\"200\": {description: ok}}\n      callbacks:\n        ev2: {$ref: '#/components/callbacks/Cb'}\n        ev:", 1)
	out := publicText(t, src)
	if strings.Contains(out, "sharedInternalDelete") || strings.Contains(out, "LeakSchema") {
		t.Fatalf("component callback leaks:\n%s", out)
	}
}

func TestRenderPublicDropsInternalOperationOfRefPathItem(t *testing.T) {
	frag := "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\npaths:\n  /p:\n    $ref: '#/components/pathItems/S'\n" +
		"components:\n  pathItems:\n    S:\n      get: {operationId: getP, tags: [t], responses: {\"200\": {description: ok}}}\n" +
		"      delete: {operationId: delP, x-internal: true, tags: [t], responses: {\"200\": {description: ok}}}\n"
	out, err := render(t, map[string]string{"a.yaml": frag})
	if err != nil {
		t.Fatal(err)
	}
	if pub := string(out[FilePublicYAML]); strings.Contains(pub, "delP") || !strings.Contains(pub, "getP") {
		t.Fatalf("public file wrong:\n%s", pub)
	}
	if !strings.Contains(string(out[FileOpenAPIYAML]), "delP") {
		t.Fatal("full file lost the internal operation")
	}
}
