//go:build dbtest

package customers_test

import (
	"context"
	"encoding/binary"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var bg = context.Background()

func uid(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("f14u04/"+tag)) }

const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (md5(':WS:' || 'r')::uuid, ':WS:', 'developer', 'Dev', 'internal', 'a', false);
INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key, is_default) VALUES (':T1:', ':WS:', 'gold', 'Gold', 'a', true), (':T2:', ':WS:', 'silver', 'Silver', 'b', false);
`

type rig struct {
	tdb   *testkit.TestDB
	h     db.DB
	svc   *customers.Service
	ctx   context.Context
	seq   atomic.Int64
	ring  *cursorkey.Ring
	limit atomic.Int64
	ws    uuid.UUID
	tag   string
}

type limitEnt struct {
	testkit.Entitlements
	max *atomic.Int64
}

func (e *limitEnt) CheckLimit(_ context.Context, _ uuid.UUID, key string, cur, add int64) error {
	if m := e.max.Load(); m >= 0 && cur+add > m {
		return apperr.EntitlementRequired(key)
	}
	return nil
}

func catalogue(typ string) (events.CatEvent, bool) {
	e, ok := eventcat.Lookup(typ)
	if !ok {
		return events.CatEvent{}, false
	}
	return events.CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: e.Audit, Topics: e.Topics}, true
}

// newRig opens a database, seeds the workspace (two tiers, the first the default, and one internal member per persona) and builds the service on the
// REAL authorizer and the REAL visibility composer over the personas of the loader.
func newRig(t *testing.T, tag string, personas map[string][]authz.Cell) *rig {
	t.Helper()
	return newRigOpts(t, tag, personas, nil)
}

// newRigOpts is newRig with a hook on the service options (the FX port and the job enqueue seam of F14-U-10).
func newRigOpts(t *testing.T, tag string, personas map[string][]authz.Cell, mut func(*customers.Options)) *rig {
	t.Helper()
	return newRigStore(t, tag, personas, mut, customers.PgStore{})
}

// newRigStore is newRigOpts over a wrapped Store (a failure injected after a real write).
func newRigStore(t *testing.T, tag string, personas map[string][]authz.Cell, mut func(*customers.Options), st customers.Store) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 12, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	ws := uid(tag)
	r := &rig{tdb: tdb, h: h, ws: ws, tag: tag}
	r.limit.Store(-1)
	az, ld := realAuth(ws, personas)
	r.ctx = events.WithDeps(bg, events.Deps{Catalogue: catalogue})
	if r.ring, err = cursorkey.New([]byte(strings.Repeat("k", 32))); err != nil {
		t.Fatal(err)
	}
	vis := visibility.NewComposerWith(az, visibility.Options{Clock: clock.System(), Snapshots: ld}, visibility.NewL1Teams(ld, nil), visibility.NewL1cOrg(nil),
		visibility.NewL2MemberType(nil, nil, nil), visibility.NewL3Permission(nil))
	next := func() uuid.UUID {
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(r.seq.Add(1)))
		return uuid.NewSHA1(uuid.NameSpaceOID, append([]byte("f14u04/id/"+t.Name()), b[:]...))
	}
	ent := &limitEnt{Entitlements: testkit.Entitlements{Keys: map[string]bool{"customers": true}}, max: &r.limit}
	opt := customers.Options{Ring: r.ring}
	if mut != nil {
		mut(&opt)
	}
	if r.svc, err = customers.New(h, az, vis, ent, st, next, opt); err != nil {
		t.Fatal(err)
	}
	tdb.OwnerExec(t, strings.NewReplacer(":WS:", ws.String(), ":T1:", uid("t1/"+tag).String(), ":T2:", uid("t2/"+tag).String()).Replace(seedTmpl))
	for p := range personas {
		r.member(t, p)
	}
	return r
}

func (r *rig) tier(n int) uuid.UUID { return uid("t" + string(rune('0'+n)) + "/" + r.tag) }

func (r *rig) member(t *testing.T, tag string) {
	t.Helper()
	u := r.user(tag)
	mt := "internal"
	if strings.HasPrefix(tag, "cust") {
		return
	}
	r.owner(t, `ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('`+u.String()+`', 'human', '`+tag+`-:WS:@example.test', 'u', now()) ON CONFLICT DO NOTHING;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  VALUES (gen_random_uuid(), ':WS:', '`+u.String()+`', '`+mt+`', md5(':WS:' || 'r')::uuid, 'active', now())`)
}

func (r *rig) user(tag string) uuid.UUID { return uid("p/" + tag + "/" + r.ws.String()) }

func (r *rig) actor(tag string) reqctx.Actor {
	u := r.user(tag)
	mt := reqctx.MemberType("internal")
	if strings.HasPrefix(tag, "cust") {
		mt = "customer"
	}
	return reqctx.Actor{WorkspaceID: r.ws, UserID: u, ActorID: u, MemberType: mt, ActorType: "user"}
}

func ptr[T any](v T) *T { return &v }

func code(err error) string {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return ""
	}
	if c, ok := ae.Extensions["code"].(string); ok {
		return c
	}
	if len(ae.Fields) > 0 {
		return ae.Fields[0].Code
	}
	return string(ae.Code)
}
