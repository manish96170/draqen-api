package conformance_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

func TestSchemathesisArgsArePinned(t *testing.T) {
	got := conformance.SchemathesisArgs("openapi.yaml", "http://localhost:8080/v1", 42)
	want := []string{"run", "openapi.yaml", "--url", "http://localhost:8080/v1", "--seed", "42", "--checks",
		"not_a_server_error,response_schema_conformance,status_code_conformance,content_type_conformance"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %v", got)
	}
	if _, ok := conformance.SchemathesisPath(); ok {
		t.Log("schemathesis is installed; the harness never starts it")
	}
}

func TestCheckHeadersRules(t *testing.T) {
	h := func(kv ...string) http.Header {
		out := http.Header{"X-Request-Id": {"r1"}}
		for i := 0; i < len(kv); i += 2 {
			out.Set(kv[i], kv[i+1])
		}
		return out
	}
	if err := conformance.CheckHeaders(h("Retry-After", "3"), 429, conformance.RequestIDOnly); err != nil {
		t.Errorf("429 with Retry-After: %v", err)
	}
	if err := conformance.CheckHeaders(h(), 429, conformance.RequestIDOnly); err == nil {
		t.Error("429 without Retry-After passed")
	}
	ep := h("X-RateLimit-Endpoint-Requests-Limit", "5", "X-RateLimit-Endpoint-Requests-Remaining", "4", "X-RateLimit-Endpoint-Requests-Reset", "9")
	if err := conformance.CheckHeaders(ep, 200, conformance.RequestIDOnly); err == nil {
		t.Error("endpoint group without a name passed")
	}
	ep.Set("X-RateLimit-Endpoint-Name", "search")
	if err := conformance.CheckHeaders(ep, 200, conformance.RequestIDOnly); err != nil {
		t.Errorf("complete endpoint group: %v", err)
	}
}
