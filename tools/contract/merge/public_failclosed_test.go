package merge

import (
	"fmt"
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

func chainDoc(n int) string {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /c:\n    $ref: '#/components/pathItems/C1'\ncomponents:\n  pathItems:\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "    C%d: {$ref: '#/components/pathItems/C%d'}\n", i, i+1)
	}
	fmt.Fprintf(&b, "    C%d:\n      get: {operationId: g, responses: {\"200\": {description: ok}}}\n      put: {operationId: p, x-internal: true, responses: {\"200\": {description: ok}}}\n", n)
	return b.String()
}

func TestPublicReferenceChainLimitIsExact(t *testing.T) {
	out := publicText(t, chainDoc(maxChain))
	if !strings.Contains(out, "operationId: g") || strings.Contains(out, "operationId: p") {
		t.Fatalf("a chain of %d references must be pruned:\n%s", maxChain, out)
	}
	_, err := publicOf(t, chainDoc(maxChain+1))
	if ps, _ := err.(Problems); len(ps) == 0 || ps[0].Code != CodePublicUnprunable {
		t.Fatalf("a chain of %d references must fail closed, got %v", maxChain+1, err)
	}
}

func TestPublicRejectsSiblingOperationOverridingTheTarget(t *testing.T) {
	src := strings.Replace(refDoc, "  /priv:\n    $ref: '#/components/pathItems/Shared'",
		"  /priv:\n    $ref: '#/components/pathItems/Shared'\n    get: {operationId: other, x-internal: true, responses: {\"200\": {description: ok}}}", 1)
	if _, err := publicOf(t, src); err == nil || !strings.Contains(err.Error(), CodePublicUnprunable) {
		t.Fatalf("a sibling operation overriding the target must fail closed, got %v", err)
	}
}

func TestPublicRejectsOverrideInsideAReferenceChain(t *testing.T) {
	src := strings.Replace(refDoc, "    Alias:\n      $ref: '#/components/pathItems/Shared'",
		"    Alias:\n      $ref: '#/components/pathItems/Shared'\n      get: {operationId: other, x-internal: true, responses: {\"200\": {description: ok}}}", 1)
	if _, err := publicOf(t, src); err == nil || !strings.Contains(err.Error(), CodePublicUnprunable) {
		t.Fatalf("an override inside a chain must fail closed, got %v", err)
	}
}
