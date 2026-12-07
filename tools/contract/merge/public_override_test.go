package merge

import (
	"strings"
	"testing"
)

func overrideDoc(sibling, target string) string {
	return "openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /p:\n    $ref: '#/components/pathItems/T'\n" + sibling +
		"components:\n  pathItems:\n    T:\n" + target + "    Alias:\n      $ref: '#/components/pathItems/T'\n"
}

const (
	okOp         = "      get: {operationId: g, responses: {\"200\": {description: ok}}}\n"
	internalOp   = "      get: {operationId: g, x-internal: true, responses: {\"200\": {description: ok}}}\n"
	internalItem = "      x-internal: true\n" + okOp
)

func wantOverride(t *testing.T, src string) {
	t.Helper()
	_, err := publicOf(t, src)
	if ps, _ := err.(Problems); len(ps) == 0 || ps[0].Code != CodeInternalOverride {
		t.Fatalf("want %s, got %v", CodeInternalOverride, err)
	}
}

func TestSiblingFalseCannotShowAnInternalTarget(t *testing.T) {
	wantOverride(t, overrideDoc("    x-internal: false\n", internalItem))
	wantOverride(t, overrideDoc("    x-internal: false\n", internalOp))
	wantOverride(t, strings.Replace(overrideDoc("    x-internal: false\n", internalOp), "$ref: '#/components/pathItems/T'\n    x-internal", "$ref: '#/components/pathItems/Alias'\n    x-internal", 1))
	chain := strings.Replace(overrideDoc("", internalOp), "    Alias:\n      $ref: '#/components/pathItems/T'\n", "    Alias:\n      $ref: '#/components/pathItems/T'\n      x-internal: false\n", 1)
	wantOverride(t, chain)
}

func TestSiblingFalseOnAPublicTargetIsANoOp(t *testing.T) {
	plain := publicText(t, overrideDoc("", okOp))
	out := publicText(t, overrideDoc("    x-internal: false\n", okOp))
	if !strings.Contains(out, "operationId: g") || strings.ReplaceAll(out, "    x-internal: false\n", "") != plain {
		t.Fatalf("a sibling false on a public target must change nothing:\n%s\nversus\n%s", out, plain)
	}
}

func TestSiblingTrueHidesAPublicTarget(t *testing.T) {
	for _, target := range []string{okOp, internalOp} {
		out := publicText(t, overrideDoc("    x-internal: true\n", target))
		if strings.Contains(out, "operationId: g") || strings.Contains(out, "/p:") {
			t.Fatalf("a sibling true must hide everything:\n%s", out)
		}
	}
}

func TestFullMergeRejectsTheSameOverride(t *testing.T) {
	frag := func(sibling, target string) string {
		return strings.ReplaceAll(overrideDoc(sibling, target), "{operationId: g,", "{operationId: g, tags: [t],")
	}
	wantCode(t, map[string]string{"a.yaml": frag("    x-internal: false\n", internalOp)}, CodeInternalOverride, "x-internal: false")
	wantCode(t, map[string]string{"a.yaml": frag("    x-internal: false\n", internalItem)}, CodeInternalOverride, "x-internal: false")
	if _, err := render(t, map[string]string{"a.yaml": frag("    x-internal: false\n", okOp)}); err != nil {
		t.Fatalf("a sibling false on a public target must merge: %v", err)
	}
}

func TestMergeItselfRejectsTheOverrideAlongAChain(t *testing.T) {
	src := strings.ReplaceAll(overrideDoc("    x-internal: false\n", internalOp), "{operationId: g,", "{operationId: g, tags: [t],")
	src = strings.Replace(src, "/p:\n    $ref: '#/components/pathItems/T'", "/p:\n    $ref: '#/components/pathItems/Alias'", 1)
	frags, err := Load(write(t, map[string]string{"a.yaml": src}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Merge(frags)
	ps, _ := err.(Problems)
	if len(ps) != 1 || ps[0].Code != CodeInternalOverride {
		t.Fatalf("want one %s from the merge, got %v", CodeInternalOverride, err)
	}
}
