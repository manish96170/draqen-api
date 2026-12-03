package visibility

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/settings"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

func nid(n int) uuid.UUID {
	return uuid.MustParse("00000000-0000-0000-0000-" + string(append([]byte("000000000000"[:12-len(itoa(n))]), itoa(n)...)))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return string(d)
}

var (
	wsID = nid(1)
	t0   = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	epA  = reqctx.Epochs{Roles: 5, Subject: 7}

	rAll, rRead, rNone, rTeam, rDenyLbl, rOwn, rStat, rCust, rGuest = nid(10), nid(11), nid(12), nid(13), nid(14), nid(15), nid(16), nid(17), nid(18)
	tm0, tm1, tm2, tm3                                              = nid(30), nid(31), nid(32), nid(33)
	lblX, orgA, cust1, uAdmin                                       = nid(61), nid(81), nid(51), nid(99)
)

var atoms = []string{"issue.read", "comment.read.external", "comment.read.internal", "project.read", "customer.read"}

func catalog() authz.MapRegistry {
	all3, in := []string{"internal", "customer", "guest"}, []string{"internal"}
	r := authz.MapRegistry{}
	for _, a := range atoms {
		mt := in
		if a == "issue.read" || a == "comment.read.external" || a == "customer.read" {
			mt = all3
		}
		r[a] = authz.AtomInfo{ID: a, MemberTypes: mt, APIScope: "read", Audit: "none"}
	}
	r["team.private.view_all"] = authz.AtomInfo{ID: "team.private.view_all", MemberTypes: in, APIScope: "read", Audit: "none"}
	r["security.level.override"] = authz.AtomInfo{ID: "security.level.override", MemberTypes: in, APIScope: "read", Audit: "none"}
	return r
}

func allowAtoms(scope string, sid uuid.UUID, conds []authz.Cond, as ...string) []authz.Cell {
	var out []authz.Cell
	for _, a := range as {
		out = append(out, authz.Cell{Atom: a, Effect: "allow", ScopeType: scope, ScopeID: sid, Conds: conds})
	}
	return out
}

type world struct {
	mu            sync.Mutex
	ws            *authz.WorkspaceSnapshot
	actors        map[uuid.UUID]*authz.ActorSnapshot
	epochs        map[uuid.UUID]reqctx.Epochs
	acLoads       int
	wsLoads       int
	block, signal chan struct{}
}

func (w *world) Workspace(context.Context, db.Querier, uuid.UUID) (*authz.WorkspaceSnapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wsLoads++
	return w.ws, nil
}

func (w *world) Actor(_ context.Context, _ db.Querier, _, u uuid.UUID) (*authz.ActorSnapshot, error) {
	w.mu.Lock()
	w.acLoads++
	a := w.actors[u]
	w.mu.Unlock()
	if a == nil {
		return nil, nil
	}
	c := *a
	return &c, nil
}

func (w *world) Epochs(_ context.Context, _ db.Querier, _, u uuid.UUID) (reqctx.Epochs, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.epochs[u], nil
}

// visLoader is the loader handed to the composer; it counts the composer's own snapshot loads apart from authz's.
type visLoader struct {
	*world
	loads         int
	block, signal chan struct{}
}

func (v *visLoader) Actor(ctx context.Context, q db.Querier, ws, u uuid.UUID) (*authz.ActorSnapshot, error) {
	v.mu.Lock()
	v.loads++
	b, sg := v.block, v.signal
	v.mu.Unlock()
	if sg != nil {
		sg <- struct{}{}
	}
	if b != nil {
		<-b
	}
	return v.world.Actor(ctx, q, ws, u)
}

type fakeEnt struct{ entitlements.Service }

func (fakeEnt) Has(context.Context, uuid.UUID, string) bool { return true }

type fakeSet struct {
	settings.Service
	val string
}

func (f fakeSet) Resolve(context.Context, db.Querier, uuid.UUID, settings.Key, settings.Context) (settings.Resolved, error) {
	return settings.Resolved{Value: json.RawMessage(f.val)}, nil
}

func txCtx(q db.Querier, user uuid.UUID, ep reqctx.Epochs) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: wsID, User: user, Epochs: ep, Q: q, Simulated: true})
}

func authzOf(t testing.TB, w *world, clk clock.Clock) authz.Authorizer {
	t.Helper()
	return authz.New(authz.Deps{Snapshots: w, Entitlements: fakeEnt{}, Settings: fakeSet{val: "true"}, Clock: clk, Registry: catalog()})
}

func toSQL(t testing.TB, c Composed) (string, []any) {
	t.Helper()
	if c.Where == nil {
		t.Fatal("nil Where")
	}
	return sqlb.Bind(c.Where, 1)
}
