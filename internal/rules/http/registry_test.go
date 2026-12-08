package ruleshttp_test

import (
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/testkit/conformance"
	ruleshttp "github.com/manish96170/draqen-api/internal/rules/http"
	"github.com/manish96170/draqen-api/internal/rules/registry"
)

type doer struct{ base *url.URL }

func (d doer) Do(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = d.base.Scheme, d.base.Host
	return http.DefaultTransport.RoundTrip(req)
}

func rulesRoutes() []router.Route {
	var out []router.Route
	for _, r := range gen.Routes {
		if r.Module == "rules" {
			out = append(out, r)
		}
	}
	return out
}

func server(t *testing.T, plan map[string]bool, gate *testkit.Authorizer) *testkit.Server {
	t.Helper()
	ent, err := router.EntitlementMW(router.Deps{}, &testkit.Entitlements{Keys: plan}, router.EntitlementOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return testkit.NewServer(t, testkit.ServerOptions{Routes: rulesRoutes(),
		Handlers: map[string]router.Handler{"ruleRegistry": ruleshttp.RuleRegistry(gate)}, Middleware: []router.Middleware{ent}})
}

func TestRouteDeclaration(t *testing.T) {
	rs := rulesRoutes()
	if len(rs) != 1 {
		t.Fatalf("rules routes = %d", len(rs))
	}
	r := rs[0]
	if r.Method != "GET" || r.Pattern != "/v1/rules/registry" || r.OperationID != "ruleRegistry" || r.Auth != "bearer" ||
		!reflect.DeepEqual(r.Permissions, []string{"rule.read"}) || r.Entitlement != "rules" || r.Cost.Base != 1 || r.Idempotent {
		t.Fatalf("route = %+v", r)
	}
}

func TestRegistryThroughTheRouter(t *testing.T) {
	s := server(t, map[string]bool{"rules": true}, &testkit.Authorizer{})
	ws := s.Workspace("alpha", "active")
	member := s.Member(t, ws, "internal")
	var got registry.Snapshot
	res := s.Do(t, member, "GET", "/v1/rules/registry", nil)
	if res.Status != http.StatusOK {
		t.Fatalf("status %d: %s", res.Status, res.Body)
	}
	res.JSON(t, &got)
	if !reflect.DeepEqual(got, registry.Default().Snapshot()) || len(got.Triggers) != 10 {
		t.Fatalf("body differs from the registry: %d triggers", len(got.Triggers))
	}
	again := s.Do(t, member, "GET", "/v1/rules/registry", nil)
	if string(again.Body) != string(res.Body) {
		t.Fatal("two responses differ")
	}
}

func TestRegistryDeniedWithoutEntitlementOrCredential(t *testing.T) {
	s := server(t, map[string]bool{}, &testkit.Authorizer{})
	ws := s.Workspace("alpha", "active")
	member := s.Member(t, ws, "internal")
	if code := rawStatus(t, s, member); code != http.StatusForbidden && code != http.StatusPaymentRequired {
		t.Fatalf("no entitlement: %d", code)
	}
	if res := s.Do(t, testkit.TestActor{}, "GET", "/v1/rules/registry", nil); res.Status != http.StatusUnauthorized {
		t.Fatalf("no credential: %d", res.Status)
	}
	if res := s.Do(t, s.Member(t, ws, "internal"), "POST", "/v1/rules/registry", nil); res.Status < 400 {
		t.Fatalf("POST accepted: %d", res.Status)
	}
}

func TestRegistryContractConformance(t *testing.T) {
	doc, err := conformance.Load("../../../contract/rules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if n := conformance.Operations(doc); n != 1 {
		t.Fatalf("operations = %d", n)
	}
	s := server(t, map[string]bool{"rules": true}, &testkit.Authorizer{})
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	member := s.Member(t, s.Workspace("alpha", "active"), "internal")
	conformance.Run(t, doc, doer{u}, conformance.Options{Header: http.Header{"Authorization": {member.Token}, "X-Draqen-Workspace": {"alpha"}}, Headers: conformance.RequestIDOnly})
}

func TestRegistryNeedsRuleRead(t *testing.T) {
	gate := &testkit.Authorizer{}
	gate.DenyAtoms("rule.read")
	s := server(t, map[string]bool{"rules": true}, gate)
	member := s.Member(t, s.Workspace("alpha", "active"), "internal")
	if code := rawStatus(t, s, member); code != http.StatusForbidden {
		t.Fatalf("without rule.read: %d", code)
	}
}

// rawStatus skips the problem-schema assertion of Server.Do: the fakes build their denials without a message.
func rawStatus(t *testing.T, s *testkit.Server, a testkit.TestActor) int {
	t.Helper()
	req, err := http.NewRequest("GET", s.URL+"/v1/rules/registry", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", a.Token)
	req.Header.Set("X-Draqen-Workspace", a.Workspace.Slug)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}
