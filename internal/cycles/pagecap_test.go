package cycles_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/settings"
)

type fixedCap int

func (c fixedCap) Cap(context.Context, db.Querier, uuid.UUID) int { return int(c) }

func TestOmittedFirstIsClampedToTheCap(t *testing.T) {
	for cp, want := range map[int]int{10: 10, 49: 49, 50: 50, 100: 50} {
		s := newServer(t)
		s.e.svc.WithPageCap(fixedCap(cp))
		if r := s.Do(t, s.me, "GET", "/v1/cycles?team_id="+teamA.String(), nil); r.Status != http.StatusOK {
			t.Fatalf("cap %d: %d", cp, r.Status)
		}
		if got := s.e.mem.lastFirst; got != want {
			t.Errorf("cap %d omitted first: store asked %d, want %d", cp, got, want)
		}
	}
}

func TestRaisedCapAccepts101AndRejects251(t *testing.T) {
	s := newServer(t)
	s.e.svc.WithPageCap(fixedCap(250))
	for first, want := range map[int]int{101: http.StatusOK, 250: http.StatusOK, 251: http.StatusBadRequest} {
		if r := s.Do(t, s.me, "GET", "/v1/cycles?team_id="+teamA.String()+"&first="+strconv.Itoa(first), nil); r.Status != want {
			t.Errorf("first=%d: %d, want %d", first, r.Status, want)
		}
	}
	s.e.svc.WithPageCap(fixedCap(10))
	if r := s.Do(t, s.me, "GET", "/v1/cycles?team_id="+teamA.String()+"&first=11", nil); r.Status != http.StatusBadRequest {
		t.Errorf("cap 10, first=11: %d", r.Status)
	}
}

func TestSettingsPageCapReadsAndBounds(t *testing.T) {
	for val, want := range map[string]int{"10": 10, "250": 250, "0": 100, "251": 100} {
		p := cycles.SettingsPageCap{Settings: fakeSettings{vals: map[settings.Key]string{cycles.KeyListPageCap: val}}}
		if got := p.Cap(context.Background(), nil, wsID); got != want {
			t.Errorf("value %s: %d, want %d", val, got, want)
		}
	}
}
