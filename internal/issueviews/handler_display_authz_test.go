package issueviews_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestPermissionAtoms(t *testing.T) {
	for _, c := range []struct {
		atom, method string
		want         int
	}{{"view.read", "GET", 404}, {"me.prefs.edit", "GET", 200}, {"me.prefs.edit", "PUT", 403}, {"me.prefs.edit", "DELETE", 403}, {"view.read", "DELETE", 404}} {
		gate := &testkit.Authorizer{}
		gate.DenyAtoms(c.atom)
		s := newServer(t, gate, newMemStore(viewID))
		me := s.Member(t, s.Workspace("alpha", "active"), "internal")
		var body io.Reader
		if c.method == "PUT" {
			body = strings.NewReader(`{"display":{}}`)
		}
		req, err := http.NewRequest(c.method, s.URL+"/v1/views/"+viewID.String()+"/me-display", body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", me.Token)
		req.Header.Set("X-Draqen-Workspace", me.Workspace.Slug)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("deny %s on %s: %d, want %d", c.atom, c.method, resp.StatusCode, c.want)
		}
	}
}
