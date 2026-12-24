package cycles_test

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
)

func TestListPicksFieldsAndRejectsBadQueries(t *testing.T) {
	s := newServer(t)
	team := teamA.String()
	s.e.create(t, teamA, 40, 7)
	var page struct {
		Nodes []map[string]any
	}
	s.Do(t, s.me, "GET", "/v1/cycles?team_id="+team+"&fields=picker", nil).JSON(t, &page)
	if len(page.Nodes) != 1 || page.Nodes[0]["counters"] != nil || page.Nodes[0]["number"] == nil {
		t.Fatalf("picker %+v", page.Nodes)
	}
	for _, q := range []string{"", "?team_id=nope", "?team_id=" + team + "&state=weird", "?team_id=" + team + "&fields=huge", "?team_id=" + team + "&first=0"} {
		if r := s.Do(t, s.me, "GET", "/v1/cycles"+q, nil); r.Status != http.StatusBadRequest {
			t.Errorf("query %q: %d", q, r.Status)
		}
	}
}

func TestDomainProblemsOnTheWire(t *testing.T) {
	s := newServer(t)
	team := teamA.String()
	body := func(from, to string) string {
		return `{"team_id":"` + team + `","starts_at":"` + from + `","ends_at":"` + to + `"}`
	}
	first := s.Do(t, s.me, "POST", "/v1/cycles", body("2026-06-01T00:00:00Z", "2026-06-08T00:00:00Z"))
	var res struct{ Cycle cycles.DTO }
	first.JSON(t, &res)
	r := s.Do(t, s.me, "POST", "/v1/cycles", body("2026-06-05T00:00:00Z", "2026-06-12T00:00:00Z"))
	if r.Status != http.StatusConflict || !bytes.Contains(r.Body, []byte(`"cycle_overlap"`)) || !bytes.Contains(r.Body, []byte(res.Cycle.ID.String())) {
		t.Fatalf("overlap %d %s", r.Status, r.Body)
	}
	if r := s.Do(t, s.me, "POST", "/v1/cycles", body("2026-07-08T00:00:00Z", "2026-07-01T00:00:00Z")); r.Status != http.StatusBadRequest {
		t.Fatalf("dates %d", r.Status)
	}
	if r := s.Do(t, s.me, "POST", "/v1/cycles", `{"starts_at":"2026-07-01T00:00:00Z","ends_at":"2026-07-08T00:00:00Z"}`); r.Status != http.StatusBadRequest {
		t.Fatalf("no team %d", r.Status)
	}
	s.e.pol.byTeam[teamB] = cycles.TeamPolicy{Enabled: false}
	off := `{"team_id":"` + teamB.String() + `","starts_at":"2026-07-01T00:00:00Z","ends_at":"2026-07-08T00:00:00Z"}`
	if r := s.Do(t, s.me, "POST", "/v1/cycles", off); r.Status != http.StatusConflict || !bytes.Contains(r.Body, []byte("cycles_disabled")) {
		t.Fatalf("disabled %d %s", r.Status, r.Body)
	}
	if r := s.Do(t, s.me, "DELETE", "/v1/cycles/"+uuid.NewString(), nil); r.Status != http.StatusNotFound {
		t.Fatalf("unknown %d", r.Status)
	}
	if r := s.Do(t, s.me, "GET", "/v1/cycles/not-a-uuid", nil); r.Status != http.StatusBadRequest {
		t.Fatalf("bad id %d", r.Status)
	}
	cur := s.e.create(t, teamA, 28, 7)
	if r := s.Do(t, s.me, "DELETE", "/v1/cycles/"+cur.ID.String(), nil); r.Status != http.StatusConflict || !bytes.Contains(r.Body, []byte("cycle_started")) {
		t.Fatalf("started %d %s", r.Status, r.Body)
	}
	up := s.e.create(t, teamA, 60, 7)
	s.e.mem.issues[up.ID] = 1
	if r := s.Do(t, s.me, "DELETE", "/v1/cycles/"+up.ID.String(), nil); r.Status != http.StatusConflict || !bytes.Contains(r.Body, []byte("cycle_has_issues")) {
		t.Fatalf("has issues %d %s", r.Status, r.Body)
	}
}

func TestListPageCapBoundary(t *testing.T) {
	s := newServer(t)
	team := teamA.String()
	for first, want := range map[string]int{"100": http.StatusOK, "101": http.StatusBadRequest, "250": http.StatusBadRequest, "251": http.StatusBadRequest} {
		if r := s.Do(t, s.me, "GET", "/v1/cycles?team_id="+team+"&first="+first, nil); r.Status != want {
			t.Errorf("first=%s: %d, want %d", first, r.Status, want)
		}
	}
}

func TestSettingsPageCapFailsToTheDefault(t *testing.T) {
	if got := (cycles.SettingsPageCap{}).Cap(context.Background(), nil, wsID); got != cycles.DefaultPageCap {
		t.Fatalf("nil settings: %d", got)
	}
}
