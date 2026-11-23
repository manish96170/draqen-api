package reqctx

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestActorRoundTripAndMust(t *testing.T) {
	ws := uuid.New()
	ctx := WithActor(context.Background(), Actor{WorkspaceID: ws, MemberType: "customer"})
	a, ok := ActorFrom(ctx)
	if !ok || a.WorkspaceID != ws || MustActor(ctx).MemberType != "customer" {
		t.Fatalf("round trip failed: %+v %v", a, ok)
	}
	if _, ok := ActorFrom(context.Background()); ok {
		t.Fatal("empty context must report no actor")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("MustActor must panic under test")
		}
	}()
	MustActor(context.Background())
}

func TestSystemActor(t *testing.T) {
	ws := uuid.New()
	s := Actor{MemberType: "guest", UserID: uuid.New(), Language: "de"}.System(ws)
	if !s.IsSystem() || s.MemberType != "internal" || s.UserID != uuid.Nil || s.WorkspaceID != ws || s.Language != "de" {
		t.Fatalf("bad system actor: %+v", s)
	}
	if (Actor{}).IsSystem() {
		t.Fatal("zero actor is not system")
	}
}

func TestMetaFromNeverNil(t *testing.T) {
	m := MetaFrom(context.Background())
	if m == nil || m.Clock == nil || m.Cost == nil || m.Clock.Now().IsZero() {
		t.Fatalf("default meta incomplete: %+v", m)
	}
	custom := &Meta{RequestID: "r1"}
	if MetaFrom(WithMeta(context.Background(), custom)) != custom {
		t.Fatal("stored meta must be returned")
	}
	if MetaFrom(WithMeta(context.Background(), nil)) == nil {
		t.Fatal("nil stored meta must fall back to default")
	}
}

func TestForJobInternalAndChain(t *testing.T) {
	ws, runAs, rule, r0 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	parent := &Meta{RequestID: "req", ChainID: uuid.New(), ChainDepth: 2, ChainRules: []uuid.UUID{r0}, Suppress: []string{"webhooks"}}
	for _, ot := range []string{"rule", "loop", "scheduler", "api"} {
		a, m := ForJob(ws, runAs, Origin{Type: ot, RefID: rule}, parent)
		if a.MemberType != "internal" || a.WorkspaceID != ws || a.OnBehalfOf != runAs {
			t.Fatalf("%s: bad actor %+v", ot, a)
		}
		if m.ChainID != parent.ChainID || m.ChainDepth != 3 || m.RequestID != "req" || m.Cost == nil || m.Cost == parent.Cost {
			t.Fatalf("%s: bad meta %+v", ot, m)
		}
	}
	_, m := ForJob(ws, runAs, Origin{Type: "rule", RefID: rule}, parent)
	if len(m.ChainRules) != 2 || m.ChainRules[1] != rule || len(parent.ChainRules) != 1 {
		t.Fatalf("chain rules wrong: %v parent %v", m.ChainRules, parent.ChainRules)
	}
	m.Suppress[0] = "x"
	if parent.Suppress[0] != "webhooks" {
		t.Fatal("suppress must be copied")
	}
	_, root := ForJob(ws, runAs, Origin{Type: "scheduler"}, nil)
	if root.ChainID == uuid.Nil || root.ChainDepth != 0 {
		t.Fatalf("root chain wrong: %+v", root)
	}
}
