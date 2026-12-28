package views

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/db"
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

type captureEmitter struct {
	*testkit.Emitter
	event events.Event
}

func (e *captureEmitter) Emit(ctx context.Context, event events.Event) error {
	e.event = event
	return e.Emitter.Emit(ctx, event)
}

type testRunner struct{ store *eventStore }

func (r testRunner) InTx(ctx context.Context, _ reqctx.Actor, fn func(context.Context, db.Tx, events.Emitter) error) error {
	e := &captureEmitter{Emitter: &testkit.Emitter{}}
	err := fn(ctx, &testkit.Tx{}, e)
	if err != nil {
		if r.store != nil {
			r.store.committed = false
		}
		return err
	}
	if r.store != nil {
		r.store.event = e.event
	}
	return nil
}

func (s *eventStore) Create(_ context.Context, _ db.Tx, _ reqctx.Actor, v View, _ Version, _ int) (View, error) {
	if s.err != nil {
		return View{}, s.err
	}
	s.committed = true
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

func TestAuditTargetsTheViewEntity(t *testing.T) {
	v := eventView(ScopeTeam)
	e := updated(v, nil, 1, auditLog(EventUpdated))
	if e.Audit == nil || e.Audit.Target.Type != entityView || e.Audit.Target.ID != v.ID || e.Audit.Target.Version == nil {
		t.Fatalf("audit: %+v", e.Audit)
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

func TestRevocationUsesFormerAudienceForEveryNarrowing(t *testing.T) {
	for _, scopes := range [][2]Scope{{ScopeTeam, ScopePersonal}, {ScopeWorkspace, ScopeTeam}} {
		before, after := eventView(scopes[0]), eventView(scopes[1])
		before.TeamID = uuid.New()
		e := revoked(before, after)
		body := e.Payload.(map[string]any)
		if !body["revoked"].(bool) || body["view_id"] != after.ID || e.Change != nil {
			t.Fatalf("event: %+v", e)
		}
		if scopes[0] == ScopeTeam && (len(e.Audience.TeamIDs) != 1 || e.Audience.TeamIDs[0] != before.TeamID) {
			t.Fatalf("team audience: %+v", e.Audience)
		}
		if scopes[0] == ScopeWorkspace && !e.Audience.Internal {
			t.Fatalf("workspace audience: %+v", e.Audience)
		}
	}
}

func TestStoreReceivesEventOnlyWithCommittedMutation(t *testing.T) {
	a := testActor()
	st := &eventStore{}
	s, err := New(&testkit.Authorizer{}, st, uuid.New, testRunner{store: st})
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
