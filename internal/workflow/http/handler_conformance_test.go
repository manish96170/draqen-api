package workflowhttp_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

type doer struct{ base *url.URL }

func (d doer) Do(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = d.base.Scheme, d.base.Host
	return http.DefaultTransport.RoundTrip(req)
}

// The two operations of contract/workflow-visibility.yaml answer as the contract says for their derived example requests.
func TestVisibilityContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../../contract/workflow-visibility.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 2 {
		t.Fatalf("operations = %d", n)
	}
	s := newServer(t, &gate{}, newMem())
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	member := s.Member(t, s.Workspace("alpha", "active"), "internal")
	conformance.Run(t, doc, doer{u}, conformance.Options{Header: http.Header{"Authorization": {member.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly})
}

// The three operations of contract/workflow-lifecycle.yaml answer as the contract says for their derived example requests.
func TestLifecycleContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../../contract/workflow-lifecycle.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 3 {
		t.Fatalf("operations = %d", n)
	}
	l := newLife()
	l.anyID = true
	s := lifeServer(t, l, &gate{})
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	member := s.Member(t, s.Workspace("alpha", "active"), "internal")
	conformance.Run(t, doc, doer{u}, conformance.Options{Header: http.Header{"Authorization": {member.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly})
}
