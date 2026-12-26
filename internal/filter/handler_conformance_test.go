package filter_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

// The two operations of contract/views-search-filters.yaml answer as the contract says for their example requests.
func TestFiltersContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../contract/views-search-filters.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 2 {
		t.Fatalf("operations = %d, want 2", n)
	}
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, doc, doer{u}, conformance.Options{Header: http.Header{"Authorization": {me.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly, ExamplesDir: examplesOf(t)})
}

type doer struct{ base *url.URL }

func (d doer) Do(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = d.base.Scheme, d.base.Host
	return http.DefaultTransport.RoundTrip(req)
}

// examplesOf copies the example files of this fragment into a directory of their own: the conformance loader globs every module of a
// directory and rejects the operations of the others.
func examplesOf(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	files, err := filepath.Glob("../../contract/examples/views-search-filters/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no example files: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "views-search-filters"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // G304: the glob is a fixed repository path
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "views-search-filters", filepath.Base(f)), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}
