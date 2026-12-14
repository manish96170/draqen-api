package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

func noInherit(t testing.TB) *engine.PgHoldings {
	t.Helper()
	h, err := engine.NewPgHoldings(engine.NoInheritance)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestNewPgHoldingsRejectsNil(t *testing.T) {
	if h, err := engine.NewPgHoldings(nil); h != nil || !errors.Is(err, engine.ErrNoInheritResolver) {
		t.Fatalf("%v %v", h, err)
	}
}

// The zero value and a nil pointer fail closed on every read: no holdings are ever returned without the resolver.
func TestZeroPgHoldingsFailsClosed(t *testing.T) {
	for _, h := range []*engine.PgHoldings{{}, nil} {
		got, err := h.Holdings(context.Background(), nil, ws, userDev, team)
		if !errors.Is(err, engine.ErrNoInheritResolver) || got.MemberType != "" || len(got.Roles) != 0 {
			t.Fatalf("%+v %v", got, err)
		}
	}
}

// A failing inherit lookup is an error from the holdings read, so the ACL read returns (false, err) and CheckChange returns an error, never an allow.
func TestInheritLookupFailureFailsClosed(t *testing.T) {
	boom := errors.New("settings down")
	r := newRig(t, "free", edge("e1", ptr(stA), stB, false, deny("role", roleQA)))
	hold := failingHold{err: boom}
	svc, err := engine.New(engine.Deps{Repo: r.repo, Epochs: r.epochs, Mode: fakeMode("free"), Holdings: hold, Gates: r.gates})
	if err != nil {
		t.Fatal(err)
	}
	ok, err := svc.TransitionAllowed(context.Background(), r.q, actor(userDev), team, wf, ptr(stA), stB)
	if ok || !errors.Is(err, boom) {
		t.Fatalf("acl: %v %v", ok, err)
	}
	d, err := svc.CheckChange(context.Background(), r.q, move(stA, stB, userDev))
	if d != nil || !errors.Is(err, boom) || r.gates.calls != 0 {
		t.Fatalf("check: %+v %v", d, err)
	}
}

type failingHold struct{ err error }

func (f failingHold) Holdings(context.Context, db.Querier, uuid.UUID, uuid.UUID, uuid.UUID) (engine.Holdings, error) {
	return engine.Holdings{}, f.err
}
