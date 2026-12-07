package merge

import (
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func genericRefs(v any, into map[string]bool) {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok && k == "$ref" {
				into[s] = true
				continue
			}
			genericRefs(x, into)
		}
	case []any:
		for _, x := range t {
			genericRefs(x, into)
		}
	}
}

// The table must see every reference of the real contract: a $ref in a position the table does not know would not keep its component.
func TestWalkSeesEveryReferenceOfTheRepositoryContract(t *testing.T) {
	frags, err := Load("../../../contract")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Merge(frags)
	if err != nil {
		t.Fatal(err)
	}
	want, got := map[string]bool{}, map[string]bool{}
	genericRefs(res.Doc, want)
	walkRefs(res.Doc, kRoot, "", func(ref, _ string) { got[ref] = true })
	var missing []string
	for r := range want {
		if !got[r] {
			missing = append(missing, r)
		}
	}
	sort.Strings(missing)
	if len(want) == 0 || len(missing) > 0 {
		t.Fatalf("%d references, the table misses %v", len(want), missing)
	}
}

func TestWalkIgnoresPayloadAndKeepsRealPositions(t *testing.T) {
	var doc map[string]any
	src := `paths:
  /p:
    get:
      x-a: {$ref: '#/x/ext'}
      parameters: [{name: q, in: query, example: {$ref: '#/x/example'}, schema: {default: {$ref: '#/x/default'}, enum: [{$ref: '#/x/enum'}], const: {$ref: '#/x/const'}, examples: [{$ref: '#/x/schemaexamples'}], properties: {example: {$ref: '#/c/prop'}, default: {$ref: '#/c/prop2'}}}}]
      responses:
        x-r: {$ref: '#/x/responsesext'}
        "200":
          description: ok
          content: {application/json: {schema: {$ref: '#/c/real'}, examples: {e: {value: {$ref: '#/x/value'}}, f: {$ref: '#/c/ex'}}}}
      callbacks:
        ev:
          x-c: {$ref: '#/x/cbext'}
          '{$url}': {post: {responses: {"200": {$ref: '#/c/cbresp'}}}}
`
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	walkRefs(doc, kRoot, "", func(ref, _ string) { got[ref] = true })
	for ref := range got {
		if strings.HasPrefix(ref, "#/x/") {
			t.Fatalf("payload %s was read as a reference", ref)
		}
	}
	for _, want := range []string{"#/c/prop", "#/c/prop2", "#/c/real", "#/c/ex", "#/c/cbresp"} {
		if !got[want] {
			t.Fatalf("real reference %s was missed (%v)", want, got)
		}
	}
}
