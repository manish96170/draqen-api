package filter_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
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
		if r.OperationID == "getFilterRegistry" {
			r.Entitlement = "" // the entitlement middleware has its own tests; TestRouteDeclared pins the value
			routes = append(routes, r)
		}
	}
	h := filter.GetFilterRegistry(filter.Deps{DB: &testkit.DB{}, Gate: gate, Defs: defs})
	return testkit.NewServer(t, testkit.ServerOptions{Routes: routes, Handlers: map[string]router.Handler{"getFilterRegistry": h}})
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
	for _, r := range gen.Routes {
		if r.OperationID == "getFilterRegistry" {
			if r.Pattern != "/v1/filters/registry" || r.Method != "GET" || len(r.Permissions) != 1 || r.Permissions[0] != "authenticated" || r.Entitlement != "core" {
				t.Fatalf("%+v", r)
			}
			return
		}
	}
	t.Fatal("route missing")
}

func get(t *testing.T, s *testkit.Server, a testkit.TestActor, inm string) *http.Response {
	t.Helper()
	req, err := http.NewRequest("GET", s.URL+"/v1/filters/registry?entity_type=issue", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", a.Token)
	req.Header.Set("X-Draqen-Workspace", a.Workspace.Slug)
	if inm != "" {
		req.Header.Set("If-None-Match", inm)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestRegistryCrossViewerCache(t *testing.T) {
	s := serverWith(t, &testkit.Authorizer{}, fakeDefs{{Key: "score", Type: "number"}})
	ws := s.Workspace("alpha", "active")
	in, cu := s.Member(t, ws, "internal"), s.Member(t, ws, "customer")
	ri, rc := get(t, s, in, ""), get(t, s, cu, "")
	if ri.StatusCode != 200 || rc.StatusCode != 200 {
		t.Fatalf("%d %d", ri.StatusCode, rc.StatusCode)
	}
	for _, r := range []*http.Response{ri, rc} {
		if r.Header.Get("Cache-Control") != "private" {
			t.Errorf("Cache-Control %q", r.Header.Get("Cache-Control"))
		}
		v := strings.ToLower(strings.Join(r.Header.Values("Vary"), ","))
		for _, h := range []string{"authorization", "cookie", "x-draqen-workspace"} {
			if !strings.Contains(v, h) {
				t.Errorf("Vary %q lacks %s", v, h)
			}
		}
	}
	ti, tc := ri.Header.Get("ETag"), rc.Header.Get("ETag")
	if ti == "" || ti == tc {
		t.Fatalf("etags %q %q", ti, tc)
	}
	if res := get(t, s, cu, ti); res.StatusCode != 200 {
		t.Errorf("internal ETag gave customer %d", res.StatusCode)
	}
	if res := get(t, s, in, ti); res.StatusCode != http.StatusNotModified {
		t.Errorf("own ETag %d", res.StatusCode)
	}
	var bi, bc filter.RegistryResponse
	_ = json.NewDecoder(ri.Body).Decode(&bi)
	_ = json.NewDecoder(rc.Body).Decode(&bc)
	if len(bi.Fields) <= len(bc.Fields) {
		t.Errorf("bodies not pruned: %d vs %d", len(bi.Fields), len(bc.Fields))
	}
}
