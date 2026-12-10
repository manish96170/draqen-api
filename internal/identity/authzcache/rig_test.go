package authzcache

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func id(n byte) uuid.UUID { return uuid.UUID{15: n} }

var (
	wsA, wsB   = id(1), id(2)
	u1, u2     = id(11), id(12)
	rOwner     = id(21)
	rDev       = id(22)
	t0         = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	cellDevAdd = []any{id(31), rDev, "issue.read", "allow", []byte(nil), "workspace", (*uuid.UUID)(nil), (*time.Time)(nil)}
)

type recorder struct {
	mu sync.Mutex
	n  map[string]int
}

func (r *recorder) Observe(e Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.n == nil {
		r.n = map[string]int{}
	}
	r.n[e.Kind+"/"+e.Op]++
}

func (r *recorder) get(kind, op string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n[kind+"/"+op]
}

func newWS(roles int64) *fakeWS {
	return &fakeWS{status: "active", roles: roles,
		roleRows: [][]any{{rOwner, "internal", (*uuid.UUID)(nil), true}, {rDev, "internal", (*uuid.UUID)(nil), false}},
		cellRows: [][]any{cellDevAdd},
		users: map[uuid.UUID]*fakeUser{
			u1: {status: "active", memberStatus: "active", memberType: "internal", subject: 1, role: rOwner, owner: true},
			u2: {status: "active", memberStatus: "active", memberType: "internal", subject: 1, role: rDev},
		}}
}

type rig struct {
	l   *Loader
	q   *fakeQ
	clk *clock.FakeClock
	rec *recorder
}

func newRig(t *testing.T, mod func(*Config)) *rig {
	t.Helper()
	r := &rig{q: newFakeQ(), clk: clock.Fake(t0), rec: &recorder{}}
	r.q.ws[wsA], r.q.ws[wsB] = newWS(5), newWS(5)
	cfg := Config{Clock: r.clk, Metrics: r.rec}
	if mod != nil {
		mod(&cfg)
	}
	l, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.l = l
	return r
}

// ctx is the context of a read-only transaction of ws (what db.Read hands out); wctx one that can write.
func (r *rig) ctx(ws uuid.UUID) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, User: u1, Q: r.q, Simulated: true})
}

func (r *rig) wctx(ws uuid.UUID) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, User: u1, Q: r.q, Simulated: true, Writes: true})
}

func (r *rig) bump(ws uuid.UUID, roles, subject int64) {
	r.q.with(ws, func(w *fakeWS) {
		w.roles += roles
		w.users[u1].subject += subject
		w.users[u2].subject += subject
	})
}

// authzTx is a read-only transaction of user u1 that started with the epoch pair (roles, subject).
func authzTx(ws uuid.UUID, q db.Querier, roles, subject int64) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, User: u1, Q: q, Simulated: true, Epochs: reqctx.Epochs{Roles: roles, Subject: subject}})
}
