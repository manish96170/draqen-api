package issueviews_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

type doer struct{ base *url.URL }

func (d doer) Do(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = d.base.Scheme, d.base.Host
	return http.DefaultTransport.RoundTrip(req)
}

// The three operations of contract/issue-views-display.yaml answer as the contract says for their derived example requests.
func TestDisplayContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../contract/issue-views-display.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 3 {
		t.Fatalf("operations = %d", n)
	}
	s := newServer(t, &testkit.Authorizer{}, newMemStore())
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	member := s.Member(t, s.Workspace("alpha", "active"), "internal")
	conformance.Run(t, doc, doer{u}, conformance.Options{Header: http.Header{"Authorization": {member.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly})
}
