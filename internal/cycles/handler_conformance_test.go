package cycles_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
)

var (
	exampleCycle = uuid.MustParse("018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b92")
	exampleTeam  = uuid.MustParse("018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91")
)

// reseed puts the example cycle back before every request, so the deleteCycle example does not starve the cases that follow it, and keeps the
// example team free of other cycles (the createCycle example must not overlap).
type reseed struct {
	s    *srv
	base *url.URL
}

func (d reseed) Do(req *http.Request) (*http.Response, error) {
	m := d.s.e.mem
	m.mu.Lock()
	m.rows = map[uuid.UUID]cycles.Cycle{exampleCycle: {ID: exampleCycle, WorkspaceID: d.s.me.Actor.WorkspaceID, TeamID: exampleTeam, Number: 1,
		StartsAt: dd(300), EndsAt: dd(307), CooldownEndsAt: dd(307), CapacityUnit: cycles.UnitPoints, Version: 1}}
	m.mu.Unlock()
	req.URL.Scheme, req.URL.Host = d.base.Scheme, d.base.Host
	return http.DefaultTransport.RoundTrip(req)
}

// The eight operations of contract/planning-cycles.yaml answer as the contract says for their derived example requests.
func TestCyclesContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../contract/planning-cycles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 8 {
		t.Fatalf("operations = %d", n)
	}
	s := newServer(t)
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	conformance.Run(t, doc, reseed{s, u}, conformance.Options{Header: http.Header{"Authorization": {s.me.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly})
}
