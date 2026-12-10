package merge

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

const internalSchemaOp = "      get:\n        operationId: g\n        tags: [t]\n        %s: true\n        responses: {\"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Hid'}}}}}\n"

func TestKeysThatDecodeToInternalAreRejected(t *testing.T) {
	for _, key := range map[string]string{
		"alias":    "*k",
		"binary":   "!!binary eC1pbnRlcm5hbA==",
		"tagged":   "!!str x-internal",
		"anchored": "&k x-internal",
	} {
		src := "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\nx-name: &k x-internal\npaths:\n  /p:\n" + fmt.Sprintf(internalSchemaOp, key) +
			"components:\n  schemas:\n    Hid: {type: object}\n"
		wantCode(t, map[string]string{"a.yaml": src}, CodeYAMLKeyNotPlain, "a.yaml")
	}
}

func TestComplexKeysAreRejected(t *testing.T) {
	if _, err := Parse([]byte("a:\n  ? [x-internal]\n  : true\n")); err == nil || !strings.Contains(err.Error(), "plain scalar") {
		t.Fatalf("complex key accepted: %v", err)
	}
}

func TestPlainInternalKeyStillWorks(t *testing.T) {
	src := "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\npaths:\n  /p:\n" + fmt.Sprintf(internalSchemaOp, "x-internal") + "components:\n  schemas:\n    Hid: {type: object}\n"
	out, err := render(t, map[string]string{"a.yaml": src})
	if err != nil {
		t.Fatal(err)
	}
	if pub := string(out[FilePublicYAML]); strings.Contains(pub, "operationId: g") || strings.Contains(pub, "Hid") {
		t.Fatalf("public file has the internal operation:\n%s", pub)
	}
}

func TestValuesOfInternalAreDecodedBeforeTheCheck(t *testing.T) {
	for _, v := range []string{"*t", "!!str true", "!!binary dHJ1ZQ=="} {
		src := "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\nx-t: &t true\npaths:\n  /p:\n    get: {operationId: g, tags: [t], x-internal: " + v + ", responses: {\"200\": {description: ok}}}\n"
		wantCode(t, map[string]string{"a.yaml": src}, CodeInternalNotBool, "")
	}
}

func TestAliasValueOfInternalIsRejectedEverywhere(t *testing.T) {
	for _, where := range []string{
		"paths:\n  /p:\n    get: {operationId: g, tags: [t], x-internal: *t, responses: {\"200\": {description: ok}}}\n",
		"paths:\n  /p:\n    x-internal: *t\n    get: {operationId: g, tags: [t], responses: {\"200\": {description: ok}}}\n",
		"paths: {}\ncomponents:\n  pathItems:\n    S:\n      x-internal: *t\n      get: {operationId: g, tags: [t], responses: {\"200\": {description: ok}}}\n",
	} {
		src := "openapi: 3.1.0\ninfo: {title: m, version: 0.0.0}\nx-t: &t true\n" + where
		wantCode(t, map[string]string{"a.yaml": src}, CodeInternalNotBool, "line")
	}
}

func TestMultiDocumentStreamIsRejected(t *testing.T) {
	for _, doc := range []string{"a: 1\n---\nb: 2\n", "a: 1\n---\n", "a: 1\n...\n---\nx-internal: true\n"} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Fatalf("multi-document stream accepted: %q", doc)
		}
	}
	if _, err := Parse([]byte("---\na: 1\n")); err != nil {
		t.Fatalf("single document with a start marker rejected: %v", err)
	}
}

func TestPathItemLevelInternalHidesEveryOperation(t *testing.T) {
	src := strings.Replace(refDoc, "  /priv:\n    $ref: '#/components/pathItems/Shared'",
		"  /priv:\n    $ref: '#/components/pathItems/Shared'\n    x-internal: true", 1)
	src = strings.Replace(src, "    Hidden:\n", "    Hidden:\n      x-internal: true\n      post: {operationId: hiddenPost, responses: {\"200\": {description: ok}}}\n", 1)
	src = strings.Replace(src, "  /cb:", "  /plain:\n    x-internal: true\n    get: {operationId: plainGet, responses: {\"200\": {description: ok}}}\n  /cb:", 1)
	out := publicText(t, src)
	if strings.Contains(out, "/priv:") || strings.Contains(out, "plainGet") || strings.Contains(out, "hiddenPost") {
		t.Fatalf("path-item-level x-internal did not hide the operations:\n%s", out)
	}
	if !strings.Contains(out, "/pub:") || !strings.Contains(out, "sharedGet") {
		t.Fatalf("other users of the target must stay:\n%s", out)
	}
	bad := strings.Replace(src, "  /plain:\n    x-internal: true", "  /plain:\n    x-internal: 'true'", 1)
	if _, err := publicOf(t, bad); err == nil || !strings.Contains(err.Error(), CodeInternalNotBool) {
		t.Fatalf("want %s, got %v", CodeInternalNotBool, err)
	}
}

func measure(f func()) (time.Duration, uint64) {
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	start := time.Now()
	f()
	d := time.Since(start)
	runtime.ReadMemStats(&b)
	return d, b.TotalAlloc - a.TotalAlloc
}

func TestLongReferenceChainsFailFast(t *testing.T) {
	for _, n := range []int{2400, 10000} {
		var err error
		var doc map[string]any
		if e := yaml.Unmarshal([]byte(chainDoc(n)), &doc); e != nil {
			t.Fatal(e)
		}
		var steps int
		d, alloc := measure(func() { _, steps, err = public(doc) })
		if ps, _ := err.(Problems); len(ps) != 1 || ps[0].Code != CodePublicUnprunable {
			t.Fatalf("chain of %d: want one %s, got %#v", n, CodePublicUnprunable, err)
		}
		if steps > n*(maxChain+2) {
			t.Fatalf("chain of %d took %d reference steps, want at most %d (%d per path item)", n, steps, n*(maxChain+2), maxChain+2)
		}
		if d > 30*time.Second || alloc > 32<<20 {
			t.Fatalf("chain of %d took %s and allocated %d MB", n, d, alloc>>20)
		}
	}
}

func TestFailedTargetsAreNotRetried(t *testing.T) {
	src := strings.Replace(fanOutDoc(16), fmt.Sprintf("    L%d:\n      get: {operationId: leaf, responses: {\"200\": {description: ok}}}\n", 16), "", 1)
	var err error
	var doc map[string]any
	if e := yaml.Unmarshal([]byte(src), &doc); e != nil {
		t.Fatal(e)
	}
	d, alloc := measure(func() { _, err = Public(doc) })
	if err == nil || !strings.Contains(err.Error(), CodePublicUnprunable) {
		t.Fatalf("want a dangling reference error, got %v", err)
	}
	if d > 2*time.Second || alloc > 32<<20 {
		t.Fatalf("took %s and allocated %d MB", d, alloc>>20)
	}
}
