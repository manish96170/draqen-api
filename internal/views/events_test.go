package views

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type eventStore struct {
	Store
	event     events.Event
	committed bool
	err       error
}

func (s *eventStore) Create(_ context.Context, _ reqctx.Actor, v View, _ Version, _ int, e events.Event) (View, error) {
	if s.err != nil {
		return View{}, s.err
	}
	s.event, s.committed = e, true
	return v, nil
}

func TestCreatedPrivateViewUsesOwnerAudience(t *testing.T) {
	v := eventView(ScopePersonal)
	e := created(v)
	if e.Type != EventCreated || len(e.Audience.UserIDs) != 1 || e.Audience.UserIDs[0] != v.OwnerID || e.Audience.Internal {
		t.Fatalf("audience: %+v", e.Audience)
	}
	if got := e.Payload.(map[string]any)["view"].(map[string]any)["filter"]; got == nil {
		t.Fatal("created event omits catalogued filter")
	}
}

func TestMinimalViewPayloads(t *testing.T) {
	v := eventView(ScopeTeam)
	for _, e := range []events.Event{deleted(v), versionRestored(v, 2)} {
		body := e.Payload.(map[string]any)
		if body["view_id"] != v.ID || body["view"] != nil || body["filter"] != nil {
			t.Fatalf("payload %s: %#v", e.Type, body)
		}
	}
}

func TestStoreReceivesEventOnlyWithCommittedMutation(t *testing.T) {
	a := testActor()
	st := &eventStore{}
	s, err := New(&testkit.Authorizer{}, st, uuid.New)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Create(context.Background(), a, CreateInput{Entity: filter.EntityIssue, Scope: ScopePersonal, Name: "mine", Filter: filter.AST{}, Display: map[string]any{}})
	if err != nil || !st.committed || st.event.Type != EventCreated {
		t.Fatalf("committed=%v event=%+v err=%v", st.committed, st.event, err)
	}
	st.err, st.committed = errors.New("write failed"), false
	if _, err = s.Create(context.Background(), a, CreateInput{Entity: filter.EntityIssue, Scope: ScopePersonal, Name: "again", Filter: filter.AST{}, Display: map[string]any{}}); !errors.Is(err, st.err) || st.committed {
		t.Fatalf("committed=%v err=%v", st.committed, err)
	}
}

func eventView(scope Scope) View {
	return View{ID: uuid.New(), WorkspaceID: uuid.New(), OwnerID: uuid.New(), Entity: filter.EntityIssue, Scope: scope, Name: "mine", Filter: filter.AST{"title": map[string]any{"contains": "mine"}}, Display: map[string]any{}, Version: 1}
}
