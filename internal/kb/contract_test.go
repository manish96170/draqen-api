package kb_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

func load(t *testing.T, file string, ops int) map[string]bool {
	t.Helper()
	doc, err := conformance.Load("../../contract/" + file)
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != ops {
		t.Fatalf("%s has %d operations, want %d (F13 section 4)", file, n, ops)
	}
	ids := map[string]bool{}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			ids[op.OperationID] = true
		}
	}
	return ids
}

// Every kb route the generated table registers is described by contract/kb.yaml or contract/kb-public.yaml. While both fragments are
// x-draqen-stability: designed the table holds none, so the check bites with the first handler.
func TestEveryRegisteredKbRouteIsInTheContract(t *testing.T) {
	spec := load(t, "kb.yaml", 44)
	for id := range load(t, "kb-public.yaml", 7) {
		spec[id] = true
	}
	for _, r := range gen.Routes {
		if strings.HasPrefix(r.Pattern, "/v1/kb/") || strings.HasPrefix(r.Pattern, "/public/v1/kb/") {
			if !spec[r.OperationID] {
				t.Errorf("%s %s (%s) is registered but not in the kb contract", r.Method, r.Pattern, r.OperationID)
			}
		}
	}
}
