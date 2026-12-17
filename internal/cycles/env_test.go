package cycles_test

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var (
	wsID  = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	teamA = uuid.MustParse("00000000-0000-4000-8000-0000000000a1")
	teamB = uuid.MustParse("00000000-0000-4000-8000-0000000000b1")
	// d0 is a Monday 2026-01-05 00:00 UTC.
	d0 = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
)

func dd(n int) time.Time { return d0.AddDate(0, 0, n) }

// rec records the staged events.
type rec struct {
	mu  sync.Mutex
	Evs []events.Event
}

func (r *rec) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Evs = append(r.Evs, ev)
	return nil
}

func (r *rec) types() []string {
	var out []string
	for _, e := range r.Evs {
		out = append(out, e.Type)
	}
	return out
}

// policy is a Policy with one TeamPolicy per team; a team missing from the map has cycles on, no cooldown and UTC.
type policy struct {
	byTeam map[uuid.UUID]cycles.TeamPolicy
	err    error
}

func (p *policy) Team(_ context.Context, _ db.Querier, _, team uuid.UUID) (cycles.TeamPolicy, error) {
	if p.err != nil {
		return cycles.TeamPolicy{}, p.err
	}
	if p.err != nil {
		return cycles.TeamPolicy{}, p.err
	}
	if tp, ok := p.byTeam[team]; ok {
		return tp, nil
	}
	return cycles.TeamPolicy{Enabled: true, Location: time.UTC}, nil
}

type env struct {
	ctx  context.Context
	tx   *testkit.Tx
	mem  *memStore
	ev   *rec
	gate *testkit.Authorizer
	pol  *policy
	svc  *cycles.Cycles
	clk  *clock.FakeClock
}

func newEnv(t testing.TB) *env {
	t.Helper()
	e := &env{mem: newMem(), ev: &rec{}, gate: &testkit.Authorizer{}, pol: &policy{byTeam: map[uuid.UUID]cycles.TeamPolicy{}}, tx: &testkit.Tx{}, clk: clock.Fake(dd(30))}
	ctx := reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: wsID, UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	e.ctx = clock.WithContext(ctx, e.clk)
	svc, err := cycles.New(&testkit.DB{}, e.mem, e.ev, e.gate, &testkit.Composer{}, e.pol)
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	return e
}

// create makes a cycle of lenDays days at day startDay of team.
func (e *env) create(t testing.TB, team uuid.UUID, startDay, lenDays int) cycles.Cycle {
	t.Helper()
	r, err := e.svc.Create(e.ctx, e.tx, cycles.CreateInput{TeamID: team, StartsAt: dd(startDay), EndsAt: dd(startDay + lenDays)})
	if err != nil {
		t.Fatalf("create day %d: %v", startDay, err)
	}
	return r.Cycle
}

func contains(b []byte, s string) bool { return bytes.Contains(b, []byte(s)) }
