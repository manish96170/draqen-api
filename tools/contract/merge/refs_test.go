package merge

import (
	"strings"
	"testing"
)

func TestResolvePointer(t *testing.T) {
	doc, _ := Parse([]byte("a: {b/c: [{d: 1}, {e: 2}], 'f g': 3, 'h~i': 4}\n"))
	ok := []string{"/a/b~1c/0/d", "/a/b~1c/1", "/a/f%20g", "/a/h~0i", "/a"}
	bad := []string{"/a/b~1c/2", "/a/b~1c/-", "/a/b~1c/01", "/a/b~1c/x", "/a/b~1c/-1", "/a/h~2i", "/a/h~", "/a/b/c", "/zz", "a/b"}
	for _, p := range ok {
		if !pointerExists(doc, p) {
			t.Errorf("%s should resolve", p)
		}
	}
	for _, p := range bad {
		if pointerExists(doc, p) {
			t.Errorf("%s should not resolve", p)
		}
	}
}

func TestRefsIntoArraysAndDotSlashFiles(t *testing.T) {
	a := mod("/x", "get", "getA", "  schemas:\n    Thing: {oneOf: [{type: string}, {type: integer}]}\n")
	b := mod("/y", "get", "getB", "  schemas:\n    One: {$ref: './a.yaml#/components/schemas/Thing/oneOf/1'}\n")
	if _, err := render(t, map[string]string{"a.yaml": a, "b.yaml": b}); err != nil {
		t.Fatal(err)
	}
	wantCode(t, map[string]string{"a.yaml": a, "b.yaml": strings.Replace(b, "oneOf/1", "oneOf/2", 1)}, CodeRefDangling, "oneOf/2")
	wantCode(t, map[string]string{"a.yaml": a, "b.yaml": strings.Replace(b, "oneOf/1", "oneOf/-", 1)}, CodeRefDangling, "oneOf/-")
	wantCode(t, map[string]string{"a.yaml": a, "b.yaml": strings.Replace(b, "'./a.yaml#", "'../a.yaml#", 1)}, CodeRefUnsupported, "../a.yaml")
	wantCode(t, map[string]string{"a.yaml": a, "b.yaml": strings.Replace(b, "#/components/schemas/Thing/oneOf/1", "#/components/schemas", 1)}, CodeRefUnsupported, "a.yaml#/components/schemas")
}

func TestOperationsResolveRefChains(t *testing.T) {
	comps := `  parameters:
    P1: {$ref: '#/components/parameters/P2'}
    P2: {$ref: '#/components/parameters/P3'}
    P3: {name: q, in: query, required: true, schema: {type: string}}
    Loop1: {$ref: '#/components/parameters/Loop2'}
    Loop2: {$ref: '#/components/parameters/Loop1'}
  requestBodies:
    B1: {$ref: '#/components/requestBodies/B2'}
    B2: {content: {application/json: {schema: {$ref: '#/components/schemas/Alias'}}}}
  schemas:
    Alias: {$ref: '#/components/schemas/Real'}
    Real: {type: object}
`
	a := mod("/x", "post", "createA", comps)
	a = strings.Replace(a, "      responses:", "      parameters: [{$ref: '#/components/parameters/P1'}]\n      requestBody: {$ref: '#/components/requestBodies/B1'}\n      responses:", 1)
	r, err := Render(write(t, map[string]string{"a.yaml": a}))
	if err == nil {
		t.Fatalf("alias loop must fail, got %d files", len(r))
	}
	a = strings.Replace(a, "    Loop1: {$ref: '#/components/parameters/Loop2'}\n    Loop2: {$ref: '#/components/parameters/Loop1'}\n", "", 1)
	out, err := render(t, map[string]string{"a.yaml": a})
	if err != nil {
		t.Fatal(err)
	}
	j := string(out[FileOperations])
	if !strings.Contains(j, `"name": "q"`) || !strings.Contains(j, `"required": true`) || !strings.Contains(j, `"body_schema": "Real"`) {
		t.Fatal(j)
	}
}
