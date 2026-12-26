package cycles_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
)

func capBody(rows ...string) string { return `{"rows":[` + strings.Join(rows, ",") + `]}` }

func capRow(u uuid.UUID, c string) string {
	return `{"user_id":"` + u.String() + `","capacity":` + c + `}`
}

func TestCapacityRoundTripOverHTTP(t *testing.T) {
	s := newServer(t)
	cy := s.e.create(t, teamA, 40, 14)
	path := "/v1/cycles/" + cy.ID.String() + "/capacity"
	r := s.Do(t, s.me, "PUT", path, capBody(capRow(uA, "20"), `{"user_id":"`+uB.String()+`","capacity":10,"availability_pct":50,"time_off_days":1.5,"note":" away "}`))
	if r.Status != http.StatusOK {
		t.Fatalf("put %d %s", r.Status, r.Body)
	}
	var out cycles.CapacityListDTO
	r.JSON(t, &out)
	if len(out.Rows) != 2 || out.CapacityTotal != 0 && out.CapacityTotal != 30 {
		t.Fatalf("%+v", out)
	}
	g := s.Do(t, s.me, "GET", path, nil)
	if g.Status != http.StatusOK {
		t.Fatalf("get %d %s", g.Status, g.Body)
	}
}

func TestCapacityPutProblems(t *testing.T) {
	s := newServer(t)
	cy := s.e.create(t, teamA, 40, 14)
	path := "/v1/cycles/" + cy.ID.String() + "/capacity"
	for _, c := range []struct {
		name, body string
		want       int
	}{
		{"no body", ``, 400},
		{"no rows", `{}`, 400},
		{"null rows", `{"rows":null}`, 400},
		{"unknown field", `{"rows":[],"extra":1}`, 400},
		{"row unknown field", `{"rows":[{"user_id":"` + uA.String() + `","capacity":1,"set_by_id":"` + uB.String() + `"}]}`, 400},
		{"missing capacity", `{"rows":[{"user_id":"` + uA.String() + `"}]}`, 400},
		{"missing user", `{"rows":[{"capacity":1}]}`, 400},
		{"string capacity", `{"rows":[{"user_id":"` + uA.String() + `","capacity":"1"}]}`, 400},
		{"negative", capBody(capRow(uA, "-1")), 400},
		{"huge", capBody(capRow(uA, "1e308")), 400},
		{"availability", `{"rows":[{"user_id":"` + uA.String() + `","capacity":1,"availability_pct":120}]}`, 400},
		{"too many", `{"rows":[` + strings.Repeat(capRow(uA, "1")+",", 200) + capRow(uA, "1") + `]}`, 400},
		{"ok empty", `{"rows":[]}`, 200},
	} {
		if got := s.status(t, "PUT", path, c.body); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	if got := s.status(t, "PUT", "/v1/cycles/not-a-uuid/capacity", capBody()); got != 400 {
		t.Errorf("bad id %d", got)
	}
	if got := s.status(t, "PUT", "/v1/cycles/"+uuid.New().String()+"/capacity", capBody(capRow(uA, "1"))); got != 404 {
		t.Errorf("unknown cycle %d", got)
	}
}

func TestCapacityAtoms(t *testing.T) {
	for _, c := range []struct {
		atom, method, body string
		want               int
	}{
		{"cycle.read", "GET", "", 404},
		{"cycle.capacity.edit", "PUT", capBody(capRow(uA, "1")), 403},
	} {
		s := newServer(t)
		cy := s.e.create(t, teamA, 40, 7)
		s.e.gate.DenyAtoms(c.atom)
		if got := s.status(t, c.method, "/v1/cycles/"+cy.ID.String()+"/capacity", c.body); got != c.want {
			t.Errorf("deny %s -> %d, want %d", c.atom, got, c.want)
		}
	}
	s := newServer(t)
	cy := s.e.create(t, teamA, 40, 7)
	s.e.gate.DenyAtoms("cycle.manage")
	if got := s.status(t, "PUT", "/v1/cycles/"+cy.ID.String()+"/capacity", capBody(capRow(uA, "1"))); got != 200 {
		t.Errorf("cycle.manage is not required: %d", got)
	}
}

func TestCapacityDisabledAnswers409WithItsCode(t *testing.T) {
	s := newServer(t)
	cy := s.e.create(t, teamA, 40, 7)
	s.capSet.off = true
	r := s.Do(t, s.me, "PUT", "/v1/cycles/"+cy.ID.String()+"/capacity", capBody(capRow(uA, "1")))
	if r.Status != http.StatusConflict || !contains(r.Body, "capacity_disabled") {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	if g := s.Do(t, s.me, "GET", "/v1/cycles/"+cy.ID.String()+"/capacity", nil); g.Status != 200 {
		t.Fatalf("reading stays possible: %d", g.Status)
	}
}
