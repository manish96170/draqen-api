package conformance_test

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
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

func platformServer(t *testing.T) (*testkit.Server, serverDoer) {
	t.Helper()
	ok := func(body any) router.Handler {
		return func(ctx context.Context, _ *router.Request) (*router.Response, error) {
			return &router.Response{Status: http.StatusOK, Body: body}, nil
		}
	}
	s := testkit.NewServer(t, testkit.ServerOptions{Routes: gen.Routes, Handlers: map[string]router.Handler{
		"getHealth":  ok(map[string]string{"status": "ok", "version": "test"}),
		"getVersion": ok(map[string]string{"version": "test", "api_version": "v1", "git_sha": "abc"}),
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
	conformance.Run(t, doc, d, conformance.Options{ExamplesDir: "testdata/examples"})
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
			if n := conformance.Operations(doc); n > 0 && base != "platform.yaml" {
				t.Errorf("%s has %d operations: add its conformance run (needs the module handlers)", base, n)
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
		if err := conformance.CheckHeaders(res.Header, res.Status); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	if err := c.CheckProblem([]byte(`{"status":404}`)); err == nil || !strings.Contains(err.Error(), "problem body") {
		t.Errorf("an incomplete problem passed: %v", err)
	}
}
