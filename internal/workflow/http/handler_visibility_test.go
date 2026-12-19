package workflowhttp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

func TestStatusVisibilityHTTP(t *testing.T) {
	m := newMem()
	s := newServer(t, &gate{}, m)
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	path := "/v1/statuses/" + status.String() + "/visibility"
	body := map[string]any{"team_id": team, "hidden_for": []any{map[string]any{"subject_type": "member_type", "member_type": "customer"}}}
	if r := s.Do(t, me, "PUT", path, body); r.Status != 200 || len(m.hidden) != 1 || len(m.events) != 1 {
		t.Fatalf("put %d %s", r.Status, r.Body)
	}
	var v teamtypes.HiddenView
	r := s.Do(t, me, "GET", path+"?team_id="+team.String(), nil)
	r.JSON(t, &v)
	if r.Status != 200 || len(v.HiddenFor) != 1 || v.HiddenFor[0].MemberType != "customer" {
		t.Fatalf("get %d %s", r.Status, r.Body)
	}
	for name, c := range map[string]struct {
		method, path, body string
		status             int
	}{
		"no team query": {"GET", path, "", 400}, "bad team query": {"GET", path + "?team_id=x", "", 400},
		"missing hidden_for": {"PUT", path, `{"team_id":"` + team.String() + `"}`, 400},
		"bad subject":        {"PUT", path, `{"team_id":"` + team.String() + `","hidden_for":[{"subject_type":"role"}]}`, 422},
		"bad status id":      {"PUT", "/v1/statuses/zz/visibility", `{"team_id":"` + team.String() + `","hidden_for":[]}`, 400},
	} {
		if r := s.Do(t, me, c.method, c.path, c.body); r.Status != c.status {
			t.Errorf("%s: %d %s", name, r.Status, r.Body)
		}
	}
	if !strings.Contains(string(mustJSON(m.hidden)), "customer") {
		t.Fatal("rejected requests changed the rows")
	}
}

func TestStatusVisibilityDeniedAndCustomer(t *testing.T) {
	g := denying("workflow.status.visibility.manage")
	m := newMem()
	s := newServer(t, g, m)
	ws := s.Workspace("alpha", "active")
	body := map[string]any{"team_id": team, "hidden_for": []any{}}
	if r := s.Do(t, s.Member(t, ws, "internal"), "PUT", "/v1/statuses/"+status.String()+"/visibility", body); r.Status != 403 && r.Status != 404 || m.hidden != nil {
		t.Fatalf("manage denied: %d", r.Status)
	}
	m.hidden = []teamtypes.HiddenFor{{SubjectType: "everyone"}}
	if r := s.Do(t, s.Member(t, ws, "customer"), "GET", "/v1/statuses/"+status.String()+"/visibility?team_id="+team.String(), nil); r.Status != 404 && r.Status != 403 {
		t.Fatalf("a customer read the rows: %d %s", r.Status, r.Body)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
