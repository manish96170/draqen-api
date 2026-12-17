package billing_test

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

func loadContract(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := conformance.Load("../../contract/billing.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 45 {
		t.Fatalf("billing.yaml has %d operations, want 45 (F25 section 4.2)", n)
	}
	return doc
}

// Every billing and instance route the generated table registers is described by contract/billing.yaml. While the fragment is
// x-draqen-stability: designed the table holds none, so the check bites with the first handler.
func TestEveryRegisteredBillingRouteIsInTheContract(t *testing.T) {
	ids := map[string]bool{}
	for _, item := range loadContract(t).Paths.Map() {
		for _, op := range item.Operations() {
			ids[op.OperationID] = true
		}
	}
	for _, r := range gen.Routes {
		p := r.Pattern
		if strings.HasPrefix(p, "/v1/billing") || strings.HasPrefix(p, "/v1/instance/") || strings.HasPrefix(p, "/v1/workspace/usage") || p == "/v1/workspace/entitlements" {
			if !ids[r.OperationID] {
				t.Errorf("%s %s (%s) is registered but not in the billing contract", r.Method, p, r.OperationID)
			}
		}
	}
}

// The mock server serves the declared examples: each one must satisfy the schema of its response.
func TestBillingExamplesValidateAgainstTheirSchema(t *testing.T) {
	n := 0
	for path, item := range loadContract(t).Paths.Map() {
		for method, op := range item.Operations() {
			for code, ref := range op.Responses.Map() {
				for _, mt := range ref.Value.Content {
					if mt.Example == nil {
						continue
					}
					n++
					if err := mt.Schema.Value.VisitJSON(mt.Example); err != nil {
						t.Errorf("%s %s %s: example does not match its schema: %v", method, path, code, err)
					}
				}
			}
		}
	}
	if n < 5 {
		t.Fatalf("examples = %d, want at least 5", n)
	}
}
