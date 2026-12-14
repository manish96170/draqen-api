package filter_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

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
