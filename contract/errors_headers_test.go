package contract

import "testing"

var everyResponseHeaders = []string{
	"X-Request-Id", "X-Draqen-Api-Version", "X-Complexity",
	"X-RateLimit-Requests-Limit", "X-RateLimit-Requests-Remaining", "X-RateLimit-Requests-Reset",
	"X-RateLimit-Complexity-Limit", "X-RateLimit-Complexity-Remaining", "X-RateLimit-Complexity-Reset",
}

func TestEveryErrorResponseCarriesTheConventionHeaders(t *testing.T) {
	common := load(t, "common.yaml")
	resps, _ := pointer(common, "#/components/responses")
	for name, r := range resps.(map[string]any) {
		for _, h := range everyResponseHeaders {
			got, ok := pointer(r, "#/headers/"+h+"/$ref")
			if !ok || got != "#/components/headers/"+h {
				t.Errorf("response %s lacks header %s", name, h)
			}
		}
	}
}

func TestConflictRetryAfterAndEndpointHeadersOnRateLimited(t *testing.T) {
	common := load(t, "common.yaml")
	for _, p := range []string{
		"#/components/responses/Conflict/headers/Retry-After",
		"#/components/responses/RateLimited/headers/Retry-After",
		"#/components/responses/RateLimited/headers/X-RateLimit-Endpoint-Requests-Limit",
		"#/components/responses/RateLimited/headers/X-RateLimit-Endpoint-Requests-Remaining",
		"#/components/responses/RateLimited/headers/X-RateLimit-Endpoint-Requests-Reset",
		"#/components/responses/RateLimited/headers/X-RateLimit-Endpoint-Name",
	} {
		if _, ok := pointer(common, p); !ok {
			t.Errorf("missing %s", p)
		}
	}
}

func TestGateFailedRequiresExtensions(t *testing.T) {
	common := load(t, "common.yaml")
	allOf, _ := pointer(common, "#/components/schemas/GateFailed/allOf")
	req, _ := pointer(allOf.([]any)[1], "#/required")
	list, _ := req.([]any)
	if len(list) != 1 || list[0] != "extensions" {
		t.Errorf("GateFailed must require extensions, got %v", req)
	}
}
