//go:build dbtest

package teams_test

import (
	"context"
	"crypto/md5"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/config/teams"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var bg = context.Background()

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

// seedTmpl: one workspace with an admin, a plain member (dev) and an outsider (out); users have no INSERT policy, so their FORCE is lifted for the script.
const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at)
  SELECT md5(':WS:' || t)::uuid, 'human', t || '-:WS:@example.test', t, now() FROM unnest(ARRAY['adm','dev','out']) t;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (md5(':WS:' || 'r')::uuid, ':WS:', 'owner', 'Owner', 'internal', 'a', true);
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at)
  SELECT md5(':WS:' || 'm_' || u)::uuid, ':WS:', md5(':WS:' || u)::uuid, 'internal', md5(':WS:' || 'r')::uuid, 'active', now() FROM unnest(ARRAY['adm','dev','out']) u;
`

type rig struct {
	h       db.DB
	tdb     *testkit.TestDB
	ws      uuid.UUID
	adm     uuid.UUID
	dev     uuid.UUID
	out     uuid.UUID
	members *testkit.Members
	az      *testkit.Authorizer
	svc     *teams.Service
	ev      *rec
	ctx     context.Context
}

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

func (r *rec) types() (out []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.Evs {
		out = append(out, e.Type)
	}
	return
}

type counts struct{ n int64 }

func (c counts) CountByTeam(context.Context, db.Querier, uuid.UUID, uuid.UUID) (int64, error) {
	return c.n, nil
}

// md5ID is md5(ws || tag)::uuid of seedTmpl.
func md5ID(ws uuid.UUID, tag string) uuid.UUID {
	sum := md5.Sum([]byte(ws.String() + tag))
	u, _ := uuid.FromBytes(sum[:])
	return u
}

func newRig(t *testing.T, tag string) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, ws: id(tag + "ws"), members: &testkit.Members{}, ev: &rec{}, ctx: bg}
	tdb.OwnerExec(t, strings.ReplaceAll(seedTmpl, ":WS:", r.ws.String()))
	r.adm, r.dev, r.out = md5ID(r.ws, "adm"), md5ID(r.ws, "dev"), md5ID(r.ws, "out")
	r.az = &testkit.Authorizer{Members: r.members}
	if r.svc, err = teams.New(teams.PgStore{}, r.ev, r.az, counts{n: 7}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) as(ws, user uuid.UUID) context.Context {
	return reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: ws, UserID: user, MemberType: "internal", ActorType: "user", ActorID: user})
}

func (r *rig) run(user uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	return r.h.WithTx(r.as(r.ws, user), db.TxOptions{Workspace: r.ws}, fn)
}

func (r *rig) create(t *testing.T, user uuid.UUID, in teams.CreateInput) (tm teams.Team, err error) {
	t.Helper()
	err = r.run(user, func(ctx context.Context, tx db.Tx) (e error) { tm, e = r.svc.Create(ctx, tx, in); return })
	return
}

func (r *rig) mustCreate(t *testing.T, key string, private bool, parent *uuid.UUID) teams.Team {
	t.Helper()
	tm, err := r.create(t, r.adm, teams.CreateInput{Key: key, Name: "Team " + key, IsPrivate: private, ParentTeamID: parent})
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

func (r *rig) update(user, team uuid.UUID, in teams.UpdateInput) (tm teams.Team, err error) {
	err = r.run(user, func(ctx context.Context, tx db.Tx) (e error) { tm, e = r.svc.Update(ctx, tx, team, in); return })
	return
}

// owner runs SQL as the schema owner with the tenant GUC set.
func (r *rig) owner(t *testing.T, sql string) {
	t.Helper()
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+r.ws.String()+"', false);\n"+sql)
}

func (r *rig) scalar(t *testing.T, sql string, args ...any) (v string) {
	t.Helper()
	err := r.h.Read(r.as(r.ws, r.adm), func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, sql, args...).Scan(&v)
	})
	if err != nil {
		t.Fatal(err)
	}
	return
}
