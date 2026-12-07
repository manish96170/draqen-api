package merge

import (
	"strings"
	"testing"
)

func TestPublicFailsClosedOnUnfollowableRef(t *testing.T) {
	for name, ref := range map[string]string{
		"missing":   "'#/components/pathItems/Nope'",
		"external":  "'other.yaml#/components/pathItems/X'",
		"wrongKind": "'#/components/schemas/PubSchema'",
	} {
		src := strings.Replace(refDoc, "/chain:\n    $ref: '#/components/pathItems/Alias'", "/chain:\n    $ref: "+ref, 1)
		if _, err := publicOf(t, src); err == nil || !strings.Contains(err.Error(), "1 contract problem") {
			t.Fatalf("%s: want fail-closed error, got %v", name, err)
		}
	}
	cyc := strings.Replace(refDoc, "Alias:\n      $ref: '#/components/pathItems/Shared'", "Alias:\n      $ref: '#/components/pathItems/Alias'", 1)
	pub, err := publicOf(t, cyc)
	ps, _ := err.(Problems)
	if pub != nil || len(ps) == 0 || ps[0].Code != CodePublicUnprunable {
		t.Fatalf("cycle: want %s, got %v", CodePublicUnprunable, err)
	}
}

func TestPublicFailsClosedOnRecursiveCallbackRef(t *testing.T) {
	src := strings.Replace(refDoc, "      delete:\n        operationId: sharedInternalDelete",
		"      post:\n        operationId: loop\n        responses: {\"200\": {description: ok}}\n        callbacks: {again: {x: {$ref: '#/components/pathItems/Shared'}}}\n      delete:\n        operationId: sharedInternalDelete", 1)
	if _, err := publicOf(t, src); err == nil || !strings.Contains(err.Error(), CodePublicUnprunable) {
		t.Fatalf("want %s, got %v", CodePublicUnprunable, err)
	}
}
