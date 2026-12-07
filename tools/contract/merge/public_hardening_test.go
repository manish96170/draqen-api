package merge

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// fanOutDoc is a callback fan-out: level i has an operation whose callbacks reference level i+1 three times.
func fanOutDoc(depth int) string {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /f:\n    $ref: '#/components/pathItems/L0'\ncomponents:\n  pathItems:\n")
	for i := range depth {
		fmt.Fprintf(&b, "    L%d:\n      post:\n        operationId: l%d\n        responses: {\"200\": {description: ok}}\n        callbacks:\n", i, i)
		for _, c := range []string{"a", "b", "c"} {
			fmt.Fprintf(&b, "          %s: {x: {$ref: '#/components/pathItems/L%d'}}\n", c, i+1)
		}
	}
	fmt.Fprintf(&b, "    L%d:\n      get: {operationId: leaf, responses: {\"200\": {description: ok}}}\n", depth)
	return b.String()
}

func TestPublicBranchingCallbackReferencesAreBounded(t *testing.T) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	pub, err := publicOf(t, fanOutDoc(12))
	runtime.ReadMemStats(&after)
	ps, _ := err.(Problems)
	if pub != nil || len(ps) == 0 || ps[0].Code != CodePublicUnprunable {
		t.Fatalf("want %s, got %v", CodePublicUnprunable, err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %s", d)
	}
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 64 {
		t.Fatalf("allocated %d MB", mb)
	}
}

func TestPublicSharedTargetsStayCorrectAndPlain(t *testing.T) {
	out := publicText(t, fanOutDoc(3))
	if strings.Contains(out, "&") || strings.Contains(out, "*") && strings.Contains(out, ": *") {
		t.Fatalf("shared subtrees were written as YAML aliases:\n%s", out)
	}
	if strings.Count(out, "operationId: leaf") != 27 {
		t.Fatalf("want 27 expanded leaves:\n%s", out)
	}
}

func TestParseRejectsMergeKeys(t *testing.T) {
	for _, doc := range []string{"a: &b {x-internal: true}\nc:\n  <<: *b\n", "c:\n  <<: {x-internal: true}\n", "c:\n  \"<<\": 1\n"} {
		if _, err := Parse([]byte(doc)); err == nil || !strings.Contains(err.Error(), "merge key") {
			t.Fatalf("merge key accepted: %q (%v)", doc, err)
		}
	}
	dir := write(t, map[string]string{"a.yaml": "paths:\n  /x:\n    get:\n      <<: {x-internal: true}\n"})
	if ps := loadErr(t, dir); len(ps) != 1 || ps[0].Code != CodeYAMLMergeKey {
		t.Fatalf("%v", ps)
	}
}

func TestPublicRejectsNonBooleanInternal(t *testing.T) {
	for _, v := range []string{"'true'", "yes", "1", "null", "'false'", "[true]"} {
		src := strings.Replace(refDoc, "x-internal: true\n        responses: {\"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/LeakSchema'}}}}}",
			"x-internal: "+v+"\n        responses: {\"200\": {description: ok}}", 1)
		_, err := publicOf(t, src)
		if ps, _ := err.(Problems); len(ps) == 0 || ps[0].Code != CodeInternalNotBool {
			t.Fatalf("x-internal: %s must give %s, got %v", v, CodeInternalNotBool, err)
		}
	}
}

func effectiveInternal(v any, found *[]string) {
	switch t := v.(type) {
	case map[string]any:
		if t["x-internal"] == true {
			*found = append(*found, fmt.Sprint(t["operationId"]))
		}
		for _, x := range t {
			effectiveInternal(x, found)
		}
	case []any:
		for _, x := range t {
			effectiveInternal(x, found)
		}
	}
}

func TestRenderedPublicFileReparsesWithoutInternalOperations(t *testing.T) {
	frag := "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\npaths:\n  /p:\n    $ref: '#/components/pathItems/S'\n" +
		"components:\n  pathItems:\n    S:\n      get: {operationId: getP, tags: [t], responses: {\"200\": {description: ok}}}\n" +
		"      delete: {operationId: delP, x-internal: true, tags: [t], responses: {\"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Hid'}}}}}}\n" +
		"  schemas:\n    Hid: {type: object}\n"
	out, err := render(t, map[string]string{"a.yaml": frag})
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(out[FilePublicYAML], &doc); err != nil {
		t.Fatal(err)
	}
	var found []string
	effectiveInternal(doc, &found)
	if len(found) > 0 || strings.Contains(string(out[FilePublicYAML]), "Hid") {
		t.Fatalf("public file has internal content %v:\n%s", found, out[FilePublicYAML])
	}
	merged := strings.Replace(frag, "delP, x-internal: true", "delP, <<: {x-internal: true}", 1)
	wantCode(t, map[string]string{"a.yaml": merged}, CodeYAMLMergeKey, "a.yaml")
}

func nestedDoc(depth int) string {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n  /n:\n    $ref: '#/components/pathItems/L0'\ncomponents:\n  pathItems:\n")
	for i := range depth {
		fmt.Fprintf(&b, "    L%d:\n      post:\n        operationId: l%d\n        responses: {\"200\": {description: ok}}\n        callbacks: {a: {x: {$ref: '#/components/pathItems/L%d'}}}\n", i, i, i+1)
	}
	fmt.Fprintf(&b, "    L%d:\n      get: {operationId: leaf, responses: {\"200\": {description: ok}}}\n", depth)
	return b.String()
}

func TestPublicCallbackNestingLimitIsEnforced(t *testing.T) {
	if _, err := publicOf(t, nestedDoc(maxPruneDepth-1)); err != nil {
		t.Fatalf("nesting within the limit failed: %v", err)
	}
	if _, err := publicOf(t, nestedDoc(maxPruneDepth+2)); err == nil || !strings.Contains(err.Error(), CodePublicUnprunable) {
		t.Fatalf("nesting beyond the limit must fail closed, got %v", err)
	}
}
