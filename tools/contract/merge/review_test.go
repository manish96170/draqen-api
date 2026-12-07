package merge

import (
	"strings"
	"testing"
)

func internalize(m string) string {
	return strings.Replace(m, "      tags: [t]", "      x-internal: true\n      tags: [t]", 1)
}

func TestPublicKeepsDiscriminatorMappingTargets(t *testing.T) {
	comps := `  schemas:
    Pet: {type: object, discriminator: {propertyName: kind, mapping: {dog: 'b.yaml#/components/schemas/Dog', cat: Cat, bird: '#/components/schemas/Bird'}}}
    Cat: {type: object}
    Bird: {type: object}
    Orphan: {type: object}
`
	a := strings.Replace(mod("/pets", "get", "listPets", comps), "      responses:\n", "      responses:\n        \"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Pet'}}}}\n", 1)
	out, err := render(t, map[string]string{"a.yaml": a, "b.yaml": mod("/dogs", "get", "listDogs", "  schemas:\n    Dog: {type: object}\n")})
	if err != nil {
		t.Fatal(err)
	}
	pub := string(out[FilePublicYAML])
	for _, want := range []string{"Cat:", "Bird:", "Dog:", "'#/components/schemas/Dog'"} {
		if !strings.Contains(pub, want) {
			t.Fatalf("public lacks %s:\n%s", want, pub)
		}
	}
	if strings.Contains(pub, "Orphan") {
		t.Fatal("orphan kept")
	}
}

func TestValidateCatchesDanglingMappingLinkAndRef(t *testing.T) {
	doc, err := Parse([]byte(`paths:
  /x:
    get:
      operationId: getX
      responses:
        "200":
          description: ok
          links: {l: {operationId: gone}, m: {operationRef: '#/paths/~1nope/get'}}
components:
  schemas:
    S: {discriminator: {propertyName: k, mapping: {a: Missing, b: '#/components/schemas/S/oneOf/3'}}, oneOf: [{$ref: '#/components/schemas/Nope'}]}
`))
	if err != nil {
		t.Fatal(err)
	}
	ps := Validate(doc, "public")
	if len(ps) != 5 {
		t.Fatalf("%v", ps)
	}
}

func TestPublicFailsWhenAReachableLinkNamesAnInternalOperation(t *testing.T) {
	a := mod("/x", "get", "getA", "")
	a = strings.Replace(a, `"404": {$ref: 'common.yaml#/components/responses/NotFound'}`, `"404": {$ref: 'common.yaml#/components/responses/NotFound'}
        "200": {description: ok, links: {l: {operationId: hidden}}}`, 1)
	_, err := render(t, map[string]string{"a.yaml": a, "b.yaml": internalize(mod("/h", "post", "hidden", ""))})
	if err == nil || !strings.Contains(err.Error(), CodeRefDangling) {
		t.Fatalf("%v", err)
	}
}

func TestInternalOperationsAreRemovedFromCallbacksAndWebhooks(t *testing.T) {
	op := mod("/x", "get", "getA", "")
	op = strings.Replace(op, "      responses:", "      callbacks:\n        ev:\n          'u':\n            post: {operationId: cbHidden, tags: [t], x-internal: true, responses: {\"200\": {description: ok}}}\n        keep:\n          'u':\n            post: {operationId: cbKept, tags: [t], responses: {\"200\": {description: ok}}}\n      responses:", 1)
	hooks := "webhooks:\n  hidden: {post: {operationId: hookHidden, tags: [t], x-internal: true, responses: {\"200\": {description: ok}}}}\n  shown: {post: {operationId: hookShown, tags: [t], responses: {\"200\": {description: ok}}}}\n"
	out, err := render(t, map[string]string{"a.yaml": op + hooks})
	if err != nil {
		t.Fatal(err)
	}
	pub, full := string(out[FilePublicYAML]), string(out[FileOpenAPIYAML])
	for _, gone := range []string{"cbHidden", "hookHidden", "hidden:", "  ev:"} {
		if strings.Contains(pub, gone) {
			t.Fatalf("public still has %s:\n%s", gone, pub)
		}
		if gone != "  ev:" && !strings.Contains(full, gone) {
			t.Fatalf("full lacks %s", gone)
		}
	}
	for _, kept := range []string{"cbKept", "hookShown"} {
		if !strings.Contains(pub, kept) {
			t.Fatalf("public lacks %s", kept)
		}
	}
	if !strings.Contains(string(out[FileOperations]), `"kind": "webhook"`) || !strings.Contains(string(out[FileOperations]), `"operation_id": "hookShown"`) {
		t.Fatalf("operations.json lacks the webhook:\n%s", out[FileOperations])
	}
}

func TestWebhookConflict(t *testing.T) {
	h := func(id string) string {
		return "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\nwebhooks:\n  evt: {post: {operationId: " + id + ", tags: [t], responses: {\"200\": {description: ok}}}}\n"
	}
	wantCode(t, map[string]string{"a.yaml": h("hookA"), "b.yaml": h("hookB")}, CodePathConflict, "webhook evt post in a.yaml, b.yaml")
}
