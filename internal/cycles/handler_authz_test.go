package cycles_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/cycles"
)

// Each operation answers the atom it needs: a read atom hides the cycle (404), the create atom on a team the caller can see is 403, the others hide.
func TestPermissionAtoms(t *testing.T) {
	team := teamA.String()
	cases := []struct {
		name, atom, method, body string
		path                     func(cycles.Cycle) string
		want                     int
	}{
		{"get needs cycle.read", "cycle.read", "GET", "", func(c cycles.Cycle) string { return "/v1/cycles/" + c.ID.String() }, 404},
		{"list needs cycle.read", "cycle.read", "GET", "", func(cycles.Cycle) string { return "/v1/cycles?team_id=" + team }, 404},
		{"create needs cycle.manage", "cycle.manage", "POST", `{"team_id":"` + team + `","starts_at":"2026-09-01T00:00:00Z","ends_at":"2026-09-08T00:00:00Z"}`,
			func(cycles.Cycle) string { return "/v1/cycles" }, 403},
		{"update needs cycle.manage", "cycle.manage", "PATCH", `{"name":"x"}`, func(c cycles.Cycle) string { return "/v1/cycles/" + c.ID.String() }, 404},
		{"delete needs cycle.manage", "cycle.manage", "DELETE", "", func(c cycles.Cycle) string { return "/v1/cycles/" + c.ID.String() }, 404},
	}
	for _, c := range cases {
		s := newServer(t)
		cy := s.e.create(t, teamA, 40, 7)
		s.e.gate.DenyAtoms(c.atom)
		if got := s.status(t, c.method, c.path(cy), c.body); got != c.want {
			t.Errorf("%s: deny %s -> %d, want %d", c.name, c.atom, got, c.want)
		}
		if len(s.e.mem.rows) != 1 || len(s.e.ev.Evs) != 1 {
			t.Errorf("%s: a denied request wrote something", c.name)
		}
	}
}

func TestReadAtomDoesNotGrantWrites(t *testing.T) {
	s := newServer(t)
	cy := s.e.create(t, teamA, 40, 7)
	s.e.gate.DenyAtoms("cycle.manage")
	if r := s.Do(t, s.me, "GET", "/v1/cycles/"+cy.ID.String(), nil); r.Status != 200 {
		t.Fatalf("read with only cycle.read: %d", r.Status)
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
