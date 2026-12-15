package cycles_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/manish96170/draqen-api/internal/cycles"
)

// A store without its cursor key cannot sign a page: the list answers 503 (fail closed, OPEN lane A) and the other operations keep working.
func TestListWithoutCursorKeyAnswers503(t *testing.T) {
	if _, err := (cycles.PgStore{}).List(context.Background(), nil, wsID, cycles.ListQuery{TeamID: teamA}); !errors.Is(err, cycles.ErrNoCursorKey) {
		t.Fatalf("store without key: %v", err)
	}
	s := newServer(t)
	s.e.mem.noKey = true
	if r := s.Do(t, s.me, "GET", "/v1/cycles?team_id="+teamA.String(), nil); r.Status != http.StatusServiceUnavailable {
		t.Fatalf("list without a cursor key: %d %s", r.Status, r.Body)
	}
	if r := s.Do(t, s.me, "GET", "/v1/cycles/"+s.e.create(t, teamA, 40, 7).ID.String(), nil); r.Status != http.StatusOK {
		t.Fatalf("get does not need the key: %d", r.Status)
	}
}
