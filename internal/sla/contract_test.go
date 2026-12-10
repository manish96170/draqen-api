package sla_test

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

// Every sla route the generated table registers is described by contract/sla.yaml. While the fragment is x-draqen-stability: designed the
// table holds none, so the check bites with the first handler.
func TestEveryRegisteredSlaRouteIsInTheContract(t *testing.T) {
	doc, err := conformance.Load("../../contract/sla.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 38 {
		t.Fatalf("sla.yaml has %d operations, want 38 (F15 section 4)", n)
	}
	ids := map[string]bool{}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			ids[op.OperationID] = true
		}
	}
	for _, r := range gen.Routes {
		if strings.HasPrefix(r.Pattern, "/v1/sla/") || strings.HasSuffix(r.Pattern, "/sla") || strings.HasSuffix(r.Pattern, "/sla/override") {
			if !ids[r.OperationID] {
				t.Errorf("%s %s (%s) is registered but not in the sla contract", r.Method, r.Pattern, r.OperationID)
			}
		}
	}
}
