package releases_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/releases"
)

func problemCode(t *testing.T, r testkit.Result) string {
	t.Helper()
	var p struct{ Code string }
	_ = json.Unmarshal(r.Body, &p)
	return p.Code
}

func TestFeatureProblems(t *testing.T) {
	s := newServer(t)
	team := uuid.New().String()
	body := `{"scope_type":"team","team_id":"` + team + `","name":"dup"}`
	s.Do(t, s.me, "POST", "/v1/versions", body)
	if r := s.Do(t, s.me, "POST", "/v1/versions", body); r.Status != 409 || problemCode(t, r) != "version_name_taken" {
		t.Fatalf("duplicate: %d %s", r.Status, r.Body)
	}
	for name, b := range map[string]string{"team scope without team": `{"scope_type":"team","name":"a"}`, "unknown field": `{"scope_type":"workspace","name":"a","x":1}`,
		"empty name": `{"scope_type":"workspace","name":""}`, "bad date": `{"scope_type":"workspace","name":"a","start_date":"x"}`} {
		if r := s.Do(t, s.me, "POST", "/v1/versions", b); r.Status != 400 {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	v := s.seed(t, releases.ScopeTeam, ptr(uuid.New()), "pub")
	s.e.mem.published[v.ID] = true
	if r := s.Do(t, s.me, "DELETE", "/v1/versions/"+v.ID.String(), nil); r.Status != 409 || problemCode(t, r) != "release_published" {
		t.Fatalf("published delete: %d %s", r.Status, r.Body)
	}
	if r := s.Do(t, s.me, "PATCH", "/v1/versions/"+v.ID.String(), `{"expected_version":9,"name":"z"}`); r.Status != 409 {
		t.Fatalf("stale: %d", r.Status)
	} else {
		var p struct {
			Extensions struct{ Current releases.DTO }
		}
		r.JSON(t, &p)
		if p.Extensions.Current.ID != v.ID {
			t.Fatalf("conflict current %+v", p.Extensions.Current)
		}
	}
	if r := s.Do(t, s.me, "GET", "/v1/versions/not-a-uuid", nil); r.Status != 400 {
		t.Fatalf("bad id %d", r.Status)
	}
	if r := s.Do(t, s.me, "GET", "/v1/versions/"+uuid.NewString(), nil); r.Status != 404 {
		t.Fatalf("unknown id %d", r.Status)
	}
	if r := s.Do(t, s.me, "GET", "/v1/versions?state=bogus", nil); r.Status != 400 {
		t.Fatalf("bad state %d", r.Status)
	}
	if r := s.Do(t, s.me, "GET", "/v1/versions?first=251", nil); r.Status != 400 {
		t.Fatalf("first 251 %d", r.Status)
	}
}

func TestListPageCapBoundary(t *testing.T) {
	s := newServer(t)
	for first, want := range map[string]int{"100": 200, "101": 400, "250": 400, "251": 400} {
		if r := s.Do(t, s.me, "GET", "/v1/versions?first="+first, nil); r.Status != want {
			t.Errorf("first=%s: %d, want %d", first, r.Status, want)
		}
	}
}
