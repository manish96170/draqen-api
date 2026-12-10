package merge

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// spell writes the reference to item C<i> in one of several equivalent ways.
func spell(i int, mode int) string {
	switch mode {
	case 0:
		return fmt.Sprintf("'#/components/pathItems/C%d'", i)
	case 1:
		return fmt.Sprintf("'#/components/pathItems/%%43%d'", i)
	}
	return fmt.Sprintf("'#/components/pathItems/C%%3%d'", i%10)
}

// spelledChainDoc has a chain C1..Cn whose links mix the spellings, a path that warms the cache with a shorter tail of the chain
// (through a callback and directly), and one that starts at C1.
func spelledChainDoc(n int, encoded bool) string {
	var b strings.Builder
	mode := func(i int) int {
		if !encoded {
			return 0
		}
		return i % 2
	}
	b.WriteString("openapi: 3.1.0\ninfo: {title: T, version: 1.0.0}\npaths:\n")
	fmt.Fprintf(&b, "  /warm:\n    $ref: %s\n", spell(3, mode(3)))
	b.WriteString("  /cb:\n    get:\n      operationId: cb\n      responses: {\"200\": {description: ok}}\n      callbacks:\n")
	fmt.Fprintf(&b, "        e: {x: {$ref: %s}}\n", spell(2, mode(2)))
	fmt.Fprintf(&b, "  /c:\n    $ref: %s\ncomponents:\n  pathItems:\n", spell(1, mode(1)))
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "    C%d: {$ref: %s}\n", i, spell(i+1, mode(i+1)))
	}
	fmt.Fprintf(&b, "    C%d:\n      get: {operationId: g, responses: {\"200\": {description: ok}}}\n      put: {operationId: p, x-internal: true, responses: {\"200\": {description: ok}}}\n", n)
	return b.String()
}

func TestEncodedSpellingsGiveTheSameDeterministicResult(t *testing.T) {
	for _, encoded := range []bool{false, true} {
		for _, n := range []int{maxChain + 1, maxChain + 2} {
			src := spelledChainDoc(n, encoded)
			for run := range 50 {
				if _, err := publicOf(t, src); err == nil || !strings.Contains(err.Error(), CodePublicUnprunable) {
					t.Fatalf("encoded=%v n=%d run %d: a chain over the limit was accepted (%v)", encoded, n, run, err)
				}
			}
		}
	}
	var first string
	for _, encoded := range []bool{false, true} {
		src := spelledChainDoc(maxChain-1, encoded)
		for run := range 50 {
			out := publicText(t, src)
			if strings.Contains(out, "operationId: p") || !strings.Contains(out, "operationId: g") {
				t.Fatalf("run %d: wrong pruning:\n%s", run, out)
			}
			if first == "" {
				first = out
			} else if out != first {
				t.Fatalf("encoded=%v run %d: the output differs", encoded, run)
			}
		}
	}
}

func TestItemNameCanonicalisesEverySpelling(t *testing.T) {
	for _, ref := range []string{"#/components/pathItems/a~1b", "#/components/pathItems/a%2Fb", "#/components/pathItems/a%7E1b", "#/components/pathItems/%61~1b"} {
		if name, ok := itemName(ref); !ok || name != "a/b" {
			t.Fatalf("%s gave %q %v", ref, name, ok)
		}
	}
	for _, ref := range []string{"#/components/pathItems/", "#/components/pathItems/a/b", "#/components/pathItems/a~2", "#/components/pathItems/%zz", "#/components/schemas/a", "other.yaml#/components/pathItems/a"} {
		if _, ok := itemName(ref); ok {
			t.Fatalf("%s was accepted", ref)
		}
	}
}

func TestEncodedLongReferenceChainsFailFast(t *testing.T) {
	for _, n := range []int{2400, 10000} {
		src := strings.ReplaceAll(chainDoc(n), "'#/components/pathItems/C", "'#/components/pathItems/%43")
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
			t.Fatal(err)
		}
		var err error
		var steps int
		d, alloc := measure(func() { _, steps, err = public(doc) })
		if ps, _ := err.(Problems); len(ps) != 1 || ps[0].Code != CodePublicUnprunable {
			t.Fatalf("chain of %d: want one %s, got %#v", n, CodePublicUnprunable, err)
		}
		// Fail fast by work, not by time: each path item costs at most maxChain+2 reference steps, however long its chain is.
		if steps > n*(maxChain+2) {
			t.Fatalf("chain of %d took %d reference steps, want at most %d (%d per path item)", n, steps, n*(maxChain+2), maxChain+2)
		}
		if alloc > 32<<20 || d > 30*time.Second {
			t.Fatalf("chain of %d took %s and allocated %d MB", n, d, alloc>>20)
		}
	}
}
