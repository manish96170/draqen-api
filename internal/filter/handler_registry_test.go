package filter_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/gen"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func server(t *testing.T, gate *testkit.Authorizer) *testkit.Server { return serverWith(t, gate, nil) }

type fakeDefs []filter.CustomFieldInfo

func (f fakeDefs) List(context.Context, filter.Entity) ([]filter.CustomFieldInfo, error) {
	return f, nil
}

func serverWith(t *testing.T, gate *testkit.Authorizer, defs filter.CustomFieldDefs) *testkit.Server {
	t.Helper()
	var routes []router.Route
	for _, r := range gen.Routes {
		if r.OperationID == "getFilterRegistry" || r.OperationID == "parseQuery" || r.OperationID == "validateFilter" {
			r.Entitlement = "" // the entitlement middleware has its own tests; TestRouteDeclared pins the value
			routes = append(routes, r)
		}
	}
	d := filter.Deps{DB: &testkit.DB{}, Gate: gate, Defs: defs}
	return testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{
		"getFilterRegistry": filter.GetFilterRegistry(d), "parseQuery": filter.ParseQuery(d), "validateFilter": filter.ValidateFilter(d)}})
}

func TestRegistryEndpoint(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	r := s.Do(t, me, "GET", "/v1/filters/registry?entity_type=customer", nil)
	if r.Status != http.StatusOK {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	var reg filter.RegistryResponse
	r.JSON(t, &reg)
	if reg.EntityType != filter.EntityCustomer || reg.RegistryVersion == "" || len(reg.Fields) != len(filter.Registry(filter.EntityCustomer)) {
		t.Fatalf("%+v", reg)
	}
	if r.Header.Get("ETag") == "" {
		t.Error("no ETag")
	}
	if bad := s.Do(t, me, "GET", "/v1/filters/registry?entity_type=bogus", nil); bad.Status != http.StatusBadRequest {
		t.Errorf("bad entity: %d", bad.Status)
	}
}

func TestRegistryPrunedWithoutFinancialAtom(t *testing.T) {
	gate := &testkit.Authorizer{}
	gate.DenyAtoms("customer.financial.read")
	s := server(t, gate)
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	var reg filter.RegistryResponse
	s.Do(t, me, "GET", "/v1/filters/registry?entity_type=customer", nil).JSON(t, &reg)
	for _, f := range reg.Fields {
		if f.Key == "arr_cents" || f.Key == "contract_end" {
			t.Errorf("%s served without the atom", f.Key)
		}
	}
}

func TestRegistryETag304(t *testing.T) {
	s := server(t, &testkit.Authorizer{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	tag := s.Do(t, me, "GET", "/v1/filters/registry?entity_type=issue", nil).Header.Get("ETag")
	req, err := http.NewRequest("GET", s.URL+"/v1/filters/registry?entity_type=issue", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", me.Token)
	req.Header.Set("X-Draqen-Workspace", me.Workspace.Slug)
	req.Header.Set("If-None-Match", tag)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusNotModified {
		t.Fatalf("%v %v", err, res)
	}
	_ = res.Body.Close()
}

func TestCustomerRegistryIsPruned(t *testing.T) {
	reg, _ := filter.BuildRegistry(filter.Ctx{MemberType: "customer"}, filter.EntityIssue, nil)
	for _, f := range reg.Fields {
		if !f.CustomerFilterable {
			t.Errorf("%s served to a customer", f.Key)
		}
	}
	if len(reg.Fields) == 0 {
		t.Fatal("customer sees nothing")
	}
}

func TestRouteDeclared(t *testing.T) {
	want := map[string]struct{ method, pattern string }{
		"getFilterRegistry": {"GET", "/v1/filters/registry"}, "parseQuery": {"POST", "/v1/filters/parse"}, "validateFilter": {"POST", "/v1/filters/validate"}}
	seen := 0
	for _, r := range gen.Routes {
		w, ok := want[r.OperationID]
		if !ok {
			continue
		}
		seen++
		if r.Pattern != w.pattern || r.Method != w.method || len(r.Permissions) != 1 || r.Permissions[0] != "authenticated" || r.Entitlement != "core" || r.Idempotent {
			t.Fatalf("%+v", r)
		}
		if r.OperationID != "getFilterRegistry" && (r.Cost.Base != 2 || r.BodyLimit != 128<<10) {
			t.Errorf("%s: cost %v body limit %d", r.OperationID, r.Cost, r.BodyLimit)
		}
	}
	if seen != len(want) {
		t.Fatalf("routes declared: %d of %d", seen, len(want))
	}
}
