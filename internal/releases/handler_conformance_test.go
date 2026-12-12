package releases_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
	"github.com/manish96170/draqen-api/internal/releases"
)

var (
	exampleVersion = uuid.MustParse("018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b90")
	exampleTeam    = uuid.MustParse("018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91")
)

// reseed puts the example version back before every request, so the deleteVersion example does not starve the cases that follow it.
type reseed struct {
	s    *srv
	base *url.URL
}

func (d reseed) Do(req *http.Request) (*http.Response, error) {
	m := d.s.e.mem
	m.mu.Lock()
	m.rows[exampleVersion] = releases.Version{ID: exampleVersion, WorkspaceID: d.s.me.Actor.WorkspaceID, ScopeType: releases.ScopeTeam, TeamID: &exampleTeam,
		Name: "seed", State: releases.StatePlanned, SortKey: "a", Origin: "native", Version: 1}
	m.mu.Unlock()
	req.URL.Scheme, req.URL.Host = d.base.Scheme, d.base.Host
	return http.DefaultTransport.RoundTrip(req)
}

// The six operations of contract/planning-versions.yaml answer as the contract says for their derived example requests.
func TestVersionsContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../contract/planning-versions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 6 {
		t.Fatalf("operations = %d", n)
	}
	s := newServer(t)
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, doc, reseed{s, u}, conformance.Options{Header: http.Header{"Authorization": {s.me.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly})
}
