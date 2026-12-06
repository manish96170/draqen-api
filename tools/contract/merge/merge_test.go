package merge

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathConflict(t *testing.T) {
	wantCode(t, map[string]string{"a.yaml": mod("/x", "get", "getA", ""), "b.yaml": mod("/x", "get", "getB", "")},
		CodePathConflict, "/x get in a.yaml, b.yaml")
}

func TestSamePathDifferentMethodsMerge(t *testing.T) {
	out, err := render(t, map[string]string{"a.yaml": mod("/x", "get", "getA", ""), "b.yaml": mod("/x", "post", "createA", "")})
	if err != nil || !strings.Contains(string(out[FileOpenAPIYAML]), "createA") {
		t.Fatalf("%v", err)
	}
}

func TestOperationIDRules(t *testing.T) {
	wantCode(t, map[string]string{"a.yaml": mod("/x", "get", "same", ""), "b.yaml": mod("/y", "get", "same", "")},
		CodeOperationIDDup, "same in a.yaml, b.yaml")
	wantCode(t, map[string]string{"a.yaml": strings.Replace(mod("/x", "get", "x", ""), "operationId: x", "summary: s", 1)},
		CodeOperationIDMissing, "/x get in a.yaml")
	wantCode(t, map[string]string{"a.yaml": strings.Replace(mod("/x", "get", "x", ""), "tags: [t]", "tags: []", 1)},
		CodeTagsMissing, "/x get in a.yaml")
}

func TestComponentClashAndRedefined(t *testing.T) {
	c := "  schemas:\n    Thing: {type: object}\n"
	wantCode(t, map[string]string{"a.yaml": mod("/x", "get", "getA", c), "b.yaml": mod("/y", "get", "getB", c)},
		CodeComponentClash, "schemas/Thing in a.yaml, b.yaml")
	wantCode(t, map[string]string{"a.yaml": mod("/x", "get", "getA", "  schemas:\n    Id: {type: integer}\n")},
		CodeComponentRedefined, "schemas/Id in common.yaml, a.yaml")
}

func TestEqualRedefinitionOfSharedComponentIsAccepted(t *testing.T) {
	if _, err := render(t, map[string]string{"a.yaml": mod("/x", "get", "getA", "  schemas:\n    Id: {type: string, format: uuid}\n")}); err != nil {
		t.Fatal(err)
	}
}

func TestDanglingRefs(t *testing.T) {
	bad := func(ref string) string {
		return mod("/x", "get", "getA", "  schemas:\n    Thing: {$ref: '"+ref+"'}\n")
	}
	wantCode(t, map[string]string{"a.yaml": bad("common.yaml#/components/schemas/Missing")}, CodeRefDangling, "Missing")
	wantCode(t, map[string]string{"a.yaml": bad("nofile.yaml#/components/schemas/Id")}, CodeRefDangling, "nofile.yaml")
	wantCode(t, map[string]string{"a.yaml": bad("#/components/schemas/Nope")}, CodeRefDangling, "Nope")
	wantCode(t, map[string]string{"a.yaml": bad("../x.yaml#/components/schemas/Id")}, CodeRefUnsupported, "../x.yaml")
	wantCode(t, map[string]string{"a.yaml": bad("https://e.test/x.yaml#/components/schemas/Id")}, CodeRefUnsupported, "https")
}

func TestCrossModuleRefIsRewritten(t *testing.T) {
	a := mod("/x", "get", "getA", "  schemas:\n    Thing: {type: object}\n")
	b := mod("/y", "get", "getB", "  schemas:\n    Other: {$ref: 'a.yaml#/components/schemas/Thing'}\n")
	out, err := render(t, map[string]string{"a.yaml": a, "b.yaml": b})
	if err != nil {
		t.Fatal(err)
	}
	if y := string(out[FileOpenAPIYAML]); strings.Contains(y, ".yaml#") || !strings.Contains(y, "'#/components/schemas/Thing'") {
		t.Fatal(y)
	}
}

func TestAliasCycle(t *testing.T) {
	c := "  responses:\n    A: {$ref: '#/components/responses/B'}\n    B: {$ref: '#/components/responses/A'}\n"
	wantCode(t, map[string]string{"a.yaml": mod("/x", "get", "getA", c)}, CodeRefCycle, "#/components/responses/")
}

func TestUndefinedSecurityScheme(t *testing.T) {
	m := strings.Replace(mod("/x", "get", "getA", ""), "      tags: [t]", "      security: [{ghost: []}]\n      tags: [t]", 1)
	wantCode(t, map[string]string{"a.yaml": m}, CodeSecurityUndefined, "ghost in GET /x")
}

func TestTagConflictAndBaseMissing(t *testing.T) {
	mk := func(d string) string {
		return mod("/x", "get", "getA", "") + "tags: [{name: t, description: " + d + "}]\n"
	}
	wantCode(t, map[string]string{"a.yaml": mk("one"), "b.yaml": strings.Replace(mk("two"), "/x", "/y", 1)}, CodeTagConflict, "t in b.yaml")
	dir := t.TempDir()
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), CodeBaseMissing) {
		t.Fatal(err)
	}
}

func TestDeterministicAndIgnoresOwnOutput(t *testing.T) {
	files := map[string]string{"b.yaml": mod("/y", "get", "getB", ""), "a.yaml": mod("/x", "get", "getA", "")}
	dir := write(t, files)
	first, err := Render(dir)
	if err != nil {
		t.Fatal(err)
	}
	for n, b := range first {
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	second, err := Render(dir)
	if err != nil {
		t.Fatal(err)
	}
	for n := range first {
		if !bytes.Equal(first[n], second[n]) {
			t.Fatalf("%s differs between runs", n)
		}
	}
}

func TestParseRejectsDuplicateKeys(t *testing.T) {
	if _, err := Parse([]byte("a: 1\na: 2\n")); err == nil {
		t.Fatal("duplicate key accepted")
	}
}
