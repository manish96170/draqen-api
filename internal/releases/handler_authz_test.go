package releases_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/releases"
)

// Each operation answers the atom it needs: a read atom hides the version (404), a write atom on a visible version is 403. updateVersion
// narrows by the fields sent (version.manage for metadata, release.manage for state).
func TestPermissionAtoms(t *testing.T) {
	cases := []struct {
		name, atom, method, body string
		path                     func(releases.Version) string
		want                     int
	}{
		{"get needs version.read", "version.read", "GET", "", func(v releases.Version) string { return "/v1/versions/" + v.ID.String() }, 404},
		{"list needs version.read", "version.read", "GET", "", func(releases.Version) string { return "/v1/versions" }, 404},
		{"issues need release.read", "release.read", "GET", "", func(v releases.Version) string { return "/v1/versions/" + v.ID.String() + "/issues" }, 404},
		{"create needs version.manage", "version.manage", "POST", `{"scope_type":"workspace","name":"n"}`, func(releases.Version) string { return "/v1/versions" }, 404},
		{"delete needs version.manage", "version.manage", "DELETE", "", func(v releases.Version) string { return "/v1/versions/" + v.ID.String() }, 404},
		{"rename needs version.manage", "version.manage", "PATCH", `{"name":"x"}`, func(v releases.Version) string { return "/v1/versions/" + v.ID.String() }, 404},
		{"state needs release.manage", "release.manage", "PATCH", `{"state":"in_progress"}`, func(v releases.Version) string { return "/v1/versions/" + v.ID.String() }, 403},
	}
	for _, c := range cases {
		s := newServer(t)
		v := s.seed(t, releases.ScopeTeam, ptr(uuid.New()), "seed")
		s.gate.DenyAtoms(c.atom)
		body := c.body
		if got := s.status(t, c.method, c.path(v), body); got != c.want {
			t.Errorf("%s: deny %s -> %d, want %d", c.name, c.atom, got, c.want)
		}
	}
}

func TestAtomsAreNotMixedUp(t *testing.T) {
	s := newServer(t)
	v := s.seed(t, releases.ScopeTeam, ptr(uuid.New()), "seed")
	s.gate.DenyAtoms("release.manage")
	if r := s.Do(t, s.me, "PATCH", "/v1/versions/"+v.ID.String(), `{"name":"renamed"}`); r.Status != 200 {
		t.Fatalf("rename without release.manage: %d %s", r.Status, r.Body)
	}
	s.gate.DenyAtoms("version.manage")
	if r := s.Do(t, s.me, "PATCH", "/v1/versions/"+v.ID.String(), `{"name":"again"}`); r.Status != 404 {
		t.Fatalf("rename without version.manage: %d", r.Status)
	}
}

// status sends a raw request: the fake authorizer renders a 403 without the message the testkit client checks on problem documents.
func (s *srv) status(t *testing.T, method, path, body string) int {
	t.Helper()
	req, err := http.NewRequest(method, s.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", s.me.Token)
	req.Header.Set("X-Draqen-Workspace", s.me.Workspace.Slug)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}
