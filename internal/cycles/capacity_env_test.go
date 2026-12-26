package cycles_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type capEnv struct {
	*env
	cap  *memCap
	gate *ownGate
	set  *capSetting
	me   uuid.UUID
	cy   cycles.Cycle
}

// newCapEnv wires the service with the capacity fakes; every user the test names is an eligible member.
func newCapEnv(t testing.TB) *capEnv {
	t.Helper()
	e := newEnv(t)
	g := &ownGate{Authorizer: e.gate}
	svc, err := cycles.New(&testkit.DB{}, e.mem, e.ev, g, &testkit.Composer{}, e.pol)
	if err != nil {
		t.Fatal(err)
	}
	set := &capSetting{}
	c := &capEnv{env: e, cap: newMemCap(), gate: g, set: set}
	c.cap.all = true
	svc.WithCapacity(c.cap, set)
	e.svc = svc
	a, _ := reqctx.ActorFrom(e.ctx)
	c.me = a.UserID
	c.cy = e.create(t, teamA, 40, 14)
	g.asked, g.scopes, e.ev.Evs = nil, nil, nil
	return c
}

func (c *capEnv) as(user uuid.UUID) context.Context {
	return reqctx.WithActor(c.ctx, reqctx.Actor{WorkspaceID: wsID, UserID: user, MemberType: "internal", ActorType: "user"})
}

func (c *capEnv) system() context.Context {
	return clock.WithContext(reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: wsID, MemberType: "internal", ActorType: "system"}), c.clk)
}

func row(u uuid.UUID, capacity float64) cycles.CapacityInput {
	return cycles.CapacityInput{UserID: u, Capacity: capacity}
}
