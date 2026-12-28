//go:build dbtest

package groups_test

import (
	"context"
	"crypto/md5"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/identity/groups"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var bg = context.Background()

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

// seedTmpl: one workspace with an admin (adm), two internal members (dev1, dev2), a customer member (cus), a guest (gst) and an outsider without a
// membership (out). r_int, r_cus and r_gst are plain roles of each member type; users have no INSERT policy, so their FORCE is lifted for the script.
const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at)
  SELECT md5(':WS:' || t)::uuid, 'human', t || '-:WS:@example.test', t, now() FROM unnest(ARRAY['adm','dev1','dev2','cus','gst','out']) t;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (md5(':WS:' || 'r')::uuid, ':WS:', 'owner', 'Owner', 'internal', 'a', true);
INSERT INTO roles (id, workspace_id, name, member_type, sort_key) VALUES
  (md5(':WS:' || 'r_int')::uuid, ':WS:', 'Plain', 'internal', 'b'),
  (md5(':WS:' || 'r_cus')::uuid, ':WS:', 'Plain customer', 'customer', 'c'),
  (md5(':WS:' || 'r_gst')::uuid, ':WS:', 'Plain guest', 'guest', 'd');
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at, expires_at)
  SELECT md5(':WS:' || 'm_' || u)::uuid, ':WS:', md5(':WS:' || u)::uuid, t, md5(':WS:' || CASE t WHEN 'internal' THEN 'r' WHEN 'customer' THEN 'r_cus' ELSE 'r_gst' END)::uuid,
    'active', now(), CASE t WHEN 'guest' THEN now() + interval '30 days' END
  FROM (VALUES ('adm','internal'), ('dev1','internal'), ('dev2','internal'), ('cus','customer'), ('gst','guest')) v(u, t);
`

type rig struct {
	h   db.DB
	tdb *testkit.TestDB
	ws  uuid.UUID
	adm uuid.UUID
	svc *groups.Service
	az  *testkit.Authorizer
	gc  *fakeGrants
}

func md5ID(ws uuid.UUID, tag string) uuid.UUID {
	sum := md5.Sum([]byte(ws.String() + tag))
	u, _ := uuid.FromBytes(sum[:])
	return u
}

func catalogue(typ string) (events.CatEvent, bool) {
	e, ok := eventcat.Lookup(typ)
	if !ok {
		return events.CatEvent{}, false
	}
	return events.CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: e.Audit, Topics: e.Topics}, true
}

func newRig(t *testing.T, tag string) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 16, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, ws: id(tag + "ws"), az: &testkit.Authorizer{}, gc: &fakeGrants{}}
	r.adm = md5ID(r.ws, "adm")
	tdb.OwnerExec(t, strings.ReplaceAll(seedTmpl, ":WS:", r.ws.String()))
	if r.svc, err = groups.New(groups.PgStore{}, groups.UnitEvents{}, r.az, groups.AuthzInv{}, r.gc); err != nil {
		t.Fatal(err)
	}
	return r
}

// seedOther adds a second workspace with its own groups' owner data and returns its id.
func (r *rig) seedOther(t *testing.T, tag string) uuid.UUID {
	t.Helper()
	ws := id(tag + "other")
	r.tdb.OwnerExec(t, strings.ReplaceAll(seedTmpl, ":WS:", ws.String()))
	return ws
}

func (r *rig) user(tag string) uuid.UUID { return md5ID(r.ws, tag) }

func (r *rig) in(ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	user := md5ID(ws, "adm")
	ctx := reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: ws, UserID: user, MemberType: "internal", ActorType: "user", ActorID: user})
	return r.h.WithTx(events.WithDeps(ctx, events.Deps{Catalogue: catalogue}), db.TxOptions{Workspace: ws}, fn)
}

func (r *rig) run(fn func(ctx context.Context, tx db.Tx) error) error { return r.in(r.ws, fn) }

func (r *rig) create(in groups.CreateInput) (g groups.Group, err error) {
	err = r.run(func(ctx context.Context, tx db.Tx) (e error) { g, e = r.svc.Create(ctx, tx, in); return })
	return
}

func (r *rig) add(g uuid.UUID, users ...uuid.UUID) (out groups.Group, err error) {
	err = r.run(func(ctx context.Context, tx db.Tx) (e error) { out, e = r.svc.AddMembers(ctx, tx, g, users); return })
	return
}

// count runs a count as the schema owner under the tenant GUC.
func (r *rig) count(t *testing.T, q string, args ...any) (n int) {
	t.Helper()
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, "SELECT set_config('app.workspace_id', $1, false)", r.ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, q, append([]any{r.ws}, args...)...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const (
	qRolesEpoch  = `SELECT coalesce(max(authz_epoch), 0) FROM authz_epochs WHERE workspace_id = $1 AND subject_id = '00000000-0000-0000-0000-000000000000'`
	qMemberEpoch = `SELECT coalesce(sum(authz_epoch), 0) FROM authz_epochs WHERE workspace_id = $1 AND subject_id <> '00000000-0000-0000-0000-000000000000'`
	qInvalidated = `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'authz.invalidated'`
	qOfType      = `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = $2`
	qMembers     = `SELECT count(*) FROM group_members WHERE workspace_id = $1 AND group_id = $2`
	qLive        = `SELECT count(*) FROM role_assignments WHERE workspace_id = $1 AND group_id = $2 AND revoked_at IS NULL`
)

// fakeGrants stands for the F02-13 escalation check: it refuses while deny is set (the actor lacks an atom of a role the group holds).
type fakeGrants struct{ deny bool }

func (f *fakeGrants) CheckGroupGrants(context.Context, db.Querier, reqctx.Actor, uuid.UUID, uuid.UUID, []uuid.UUID) error {
	if f.deny {
		return groups.ErrEscalationForbidden
	}
	return nil
}
