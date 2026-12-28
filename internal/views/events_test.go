package views

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type recordedEmitter struct {
	events []Emitted
	err    error
}

func (r *recordedEmitter) Emit(_ context.Context, e Emitted) error {
	r.events = append(r.events, e)
	return r.err
}

type eventStore struct {
	Store
	created bool
	v       View
}

func (s *eventStore) Create(_ context.Context, _ reqctx.Actor, v View, _ Version, _ int) (View, error) {
	s.created, s.v = true, v
	return v, nil
}

func TestCreatedPrivateViewIsOwnerScoped(t *testing.T) {
	v := eventView(ScopePersonal)
	e := created(v)
	if e.Type != EventCreated || !e.Private || e.Audit != nil || e.View.Filter == nil {
		t.Fatalf("unexpected event: %+v", e)
	}
}

func TestSharedDeleteAndRestoreCarryAudit(t *testing.T) {
	v := eventView(ScopeTeam)
	for _, e := range []Emitted{updated(v, nil, 2, auditForUpdate(v, v)), deleted(v), restored(v), versionRestored(v, 2)} {
		if e.Audit == nil || e.Audit.Action != e.Type || e.Audit.Level != "log" || e.Audit.Outcome != "success" {
			t.Fatalf("invalid audit: %+v", e)
		}
	}
}

func TestCreateEmitsOnlyAfterStoreSucceeds(t *testing.T) {
	a := testActor()
	st := &eventStore{}
	em := &recordedEmitter{}
	s, err := New(&testkit.Authorizer{}, st, uuid.New, em)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Create(context.Background(), a, CreateInput{Entity: filter.EntityIssue, Scope: ScopePersonal, Name: "mine", Filter: filter.AST{}, Display: map[string]any{}})
	if err != nil || !st.created || len(em.events) != 1 {
		t.Fatalf("created=%v events=%d err=%v", st.created, len(em.events), err)
	}
}

func TestEmitterFailureIsReturnedAfterCommit(t *testing.T) {
	a := testActor()
	st := &eventStore{}
	em := &recordedEmitter{err: errors.New("outbox unavailable")}
	s, err := New(&testkit.Authorizer{}, st, uuid.New, em)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Create(context.Background(), a, CreateInput{Entity: filter.EntityIssue, Scope: ScopePersonal, Name: "mine", Filter: filter.AST{}, Display: map[string]any{}})
	if !st.created || !errors.Is(err, em.err) {
		t.Fatalf("created=%v err=%v", st.created, err)
	}
}

func eventView(scope Scope) View {
	return View{ID: uuid.New(), WorkspaceID: uuid.New(), OwnerID: uuid.New(), Entity: filter.EntityIssue, Scope: scope, Name: "mine", Filter: filter.AST{"title": map[string]any{"contains": "mine"}}, Display: map[string]any{}, Version: 1}
}
