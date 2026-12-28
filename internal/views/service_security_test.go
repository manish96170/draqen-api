package views

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestSeedSystemRejectsNonSystemActor(t *testing.T) {
	s, err := New(&testkit.Authorizer{}, &atomicStore{}, uuid.New)
	if err != nil {
		t.Fatal(err)
	}
	a := reqctx.Actor{WorkspaceID: uuid.New(), UserID: uuid.New(), ActorType: "user"}
	if err = s.SeedSystem(context.Background(), a, uuid.New(), []string{"team.active"}); err == nil {
		t.Fatal("seed accepted a user actor")
	}
}

func TestSeedSystemRejectsFabricatedContextActor(t *testing.T) {
	s, err := New(&testkit.Authorizer{}, &atomicStore{}, uuid.New)
	if err != nil {
		t.Fatal(err)
	}
	user := reqctx.Actor{WorkspaceID: uuid.New(), UserID: uuid.New(), ActorType: "user"}
	fabricated := reqctx.Actor{WorkspaceID: user.WorkspaceID, ActorType: "system", MemberType: "internal"}
	ctx := reqctx.WithActor(context.Background(), fabricated)
	if err = s.SeedSystem(ctx, user, uuid.New(), []string{"team.active"}); err == nil {
		t.Fatal("fabricated context actor accepted")
	}
}

func TestSystemViewsCannotChange(t *testing.T) {
	a := testActor()
	st := &atomicStore{v: systemView(a)}
	s, _ := New(&testkit.Authorizer{}, st, uuid.New)
	name := "changed"
	if _, err := s.Update(context.Background(), a, UpdateInput{ID: st.v.ID, ExpectedVersion: 1, Name: &name}); err == nil {
		t.Fatal("system view updated")
	}
	if err := s.Delete(context.Background(), a, st.v.ID); err == nil {
		t.Fatal("system view deleted")
	}
	if _, err := s.Restore(context.Background(), a, st.v.ID); err == nil {
		t.Fatal("system view restored")
	}
}

func TestSavedFilterCapAndResultState(t *testing.T) {
	big := filter.AST{"title": map[string]any{"contains": string(make([]byte, maxStoredFilterBytes))}}
	if err := storedFilterOK(big); err == nil {
		t.Fatal("large saved filter accepted")
	}
	v := View{Entity: filter.EntityIssue, Scope: ScopeTeam, Name: "ok"}
	if err := validateView(v); err == nil {
		t.Fatal("team state without team accepted")
	}
}

func testActor() reqctx.Actor {
	return reqctx.Actor{WorkspaceID: uuid.New(), UserID: uuid.New(), ActorType: "user", MemberType: "internal"}
}

func systemView(a reqctx.Actor) View {
	return View{ID: uuid.New(), WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, Entity: filter.EntityIssue, Scope: ScopeWorkspace, Name: "all", Filter: filter.AST{}, Display: map[string]any{}, Version: 1, LastVersionNo: 1, IsSystem: true, SystemKey: "all"}
}
