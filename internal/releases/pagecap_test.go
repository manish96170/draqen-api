package releases_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type fixedCap int

func (c fixedCap) Cap(context.Context, db.Querier, uuid.UUID) int { return int(c) }

func TestOmittedFirstIsClampedToTheCap(t *testing.T) {
	v := func(s *srv) string {
		return "/v1/versions/" + s.seed(t, "workspace", nil, "v1").ID.String() + "/issues"
	}
	for cp, want := range map[int]int{10: 10, 49: 49, 50: 50, 100: 50} {
		s := newServer(t)
		s.e.svc.WithPageCap(fixedCap(cp))
		if r := s.Do(t, s.me, "GET", "/v1/versions", nil); r.Status != http.StatusOK {
			t.Fatalf("cap %d list: %d", cp, r.Status)
		}
		if got := s.e.mem.lastFirst; got != want {
			t.Errorf("cap %d listVersions omitted first: %d, want %d", cp, got, want)
		}
		s.e.mem.lastFirst = -1
		if r := s.Do(t, s.me, "GET", v(s), nil); r.Status != http.StatusOK {
			t.Fatalf("cap %d issues: %d %s", cp, r.Status, r.Body)
		}
		if got := s.e.mem.lastFirst; got != want {
			t.Errorf("cap %d listVersionIssues omitted first: %d, want %d", cp, got, want)
		}
	}
}

func TestRaisedCapAccepts101AndRejects251(t *testing.T) {
	s := newServer(t)
	s.e.svc.WithPageCap(fixedCap(250))
	for first, want := range map[int]int{101: http.StatusOK, 250: http.StatusOK, 251: http.StatusBadRequest} {
		if r := s.Do(t, s.me, "GET", "/v1/versions?first="+strconv.Itoa(first), nil); r.Status != want {
			t.Errorf("first=%d: %d, want %d", first, r.Status, want)
		}
	}
	s.e.svc.WithPageCap(fixedCap(10))
	if r := s.Do(t, s.me, "GET", "/v1/versions?first=11", nil); r.Status != http.StatusBadRequest {
		t.Errorf("cap 10, first=11: %d", r.Status)
	}
}
