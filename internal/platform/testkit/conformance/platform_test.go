package conformance_test

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/health"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

const contractDir = "../../../../contract"

// serverDoer sends to the in-process httptest server of the testkit.
type serverDoer struct{ base *url.URL }

func (d serverDoer) Do(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = d.base.Scheme, d.base.Host
	return http.DefaultTransport.RoundTrip(req)
}

type readyProber struct{}

func (readyProber) Probe(context.Context) db.Status {
	return db.Status{Mode: db.ModePG, Reachable: true}
}

// ops.yaml runs through the real router chain with the real readiness handler (reachable database): the 200 body is validated against the schema.
func TestOpsContractAgainstRouter(t *testing.T) {
	doc, err := conformance.Load(filepath.Join(contractDir, "ops.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, d := platformServer(t)
	conformance.Run(t, doc, d, conformance.Options{Headers: conformance.RequestIDOnly})
}

func platformServer(t *testing.T) (*testkit.Server, serverDoer) {
	t.Helper()
	ok := func(body any) router.Handler {
		return func(ctx context.Context, _ *router.Request) (*router.Response, error) {
			return &router.Response{Status: http.StatusOK, Body: body}, nil
		}
	}
	var routes []router.Route
	for _, r := range gen.Routes {
		if r.Module == "platform" {
			routes = append(routes, r)
		}
	}
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{
		"getHealth":      ok(map[string]string{"status": "ok", "version": "test"}),
		"getVersion":     ok(map[string]string{"version": "test", "api_version": "v1", "git_sha": "abc"}),
		"getHealthReady": health.Ready(readyProber{}, nil),
	}})
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	return s, serverDoer{u}
}

// The platform fragment is the one real contract fragment today; its two routes run through the real router chain.
func TestPlatformContractAgainstRouter(t *testing.T) {
	doc, err := conformance.Load(filepath.Join(contractDir, "platform.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 2 {
		t.Fatalf("operations = %d, want 2", n)
	}
	_, d := platformServer(t)
	conformance.Run(t, doc, d, conformance.Options{ExamplesDir: "testdata/examples", Headers: conformance.RequestIDOnly})
}

// Every fragment of contract/ loads standalone; a fragment that gains operations must also pass the harness (a placeholder has none).
func TestEveryFragmentLoads(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(contractDir, "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fragments: %v", err)
	}
	for _, f := range files {
		base := filepath.Base(f)
		if base == "breaking-allow.yaml" || base == "common.yaml" {
			continue
		}
		t.Run(base, func(t *testing.T) {
			doc, err := conformance.Load(f)
			if err != nil {
				t.Fatal(err)
			}
			if doc.Extensions["x-draqen-stability"] == "designed" {
				return // designed: in the contract, no handler yet; the routes generator emits no route for it
			}
			if n := conformance.Operations(doc); n > 0 && base != "platform.yaml" && base != "ops.yaml" && base != "rules.yaml" && base != "issue-views-display.yaml" && base != "views-search-registry.yaml" && base != "views-search-filters.yaml" && base != "workflow-visibility.yaml" && base != "workflow-lifecycle.yaml" && base != "fields-defs.yaml" && base != "fields-matrix.yaml" && base != "planning-cycles.yaml" && base != "planning-versions.yaml" {
				t.Errorf("%s has %d operations: add its conformance run (needs the module handlers; ops.yaml runs in TestOpsContractAgainstRouter; rules.yaml runs in internal/rules/http, issue-views-display.yaml in internal/issueviews, views-search-registry.yaml and views-search-filters.yaml in internal/filter, workflow-visibility.yaml and workflow-lifecycle.yaml in internal/workflow/http, fields-defs.yaml and fields-matrix.yaml in internal/fields/http, planning-cycles.yaml in internal/cycles, planning-versions.yaml in internal/releases)", base, n)
			}
		})
	}
}

func TestRouterErrorBodiesAreProblems(t *testing.T) {
	doc, err := conformance.Load(filepath.Join(contractDir, "platform.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := conformance.NewChecker(doc)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := platformServer(t)
	for _, path := range []string{"/v1/nope", "/v1/health/x"} {
		res := s.Do(t, testkit.TestActor{}, http.MethodGet, path, nil)
		if res.Status != http.StatusNotFound {
			t.Fatalf("%s: status %d", path, res.Status)
		}
		if err := c.CheckProblem(res.Body); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		if err := conformance.CheckHeaders(res.Header, res.Status, conformance.RequestIDOnly); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	if err := c.CheckProblem([]byte(`{"status":404}`)); err == nil || !strings.Contains(err.Error(), "problem body") {
		t.Errorf("an incomplete problem passed: %v", err)
	}
}

// OPEN (F19 limiter wiring): the platform chain emits X-Request-Id only. The profile above asserts what is emitted today; this test pins the
// exact gap, so it fails (and the profile must be dropped) once the section 8 headers are emitted.
func TestPlatformMissesTheRateLimitHeadersToday(t *testing.T) {
	s, _ := platformServer(t)
	res := s.Do(t, testkit.TestActor{}, http.MethodGet, "/v1/health", nil)
	want := []string{"X-RateLimit-Requests-Limit", "X-RateLimit-Requests-Remaining", "X-RateLimit-Requests-Reset",
		"X-RateLimit-Complexity-Limit", "X-RateLimit-Complexity-Remaining", "X-RateLimit-Complexity-Reset", "X-Complexity"}
	if got := conformance.MissingHeaders(res.Header); !reflect.DeepEqual(got, want) {
		t.Fatalf("missing headers = %v, want %v", got, want)
	}
	if err := conformance.CheckHeaders(res.Header, res.Status, conformance.StrictHeaders); err == nil {
		t.Fatal("strict profile accepted a response without the rate-limit headers")
	}
}
