//go:build dbtest

package authzcache_test

import (
	"context"
	"crypto/md5"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/identity/authzcache"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var (
	wsA = uuid.MustParse("0000000a-0000-4000-8000-00000000000a")
	wsB = uuid.MustParse("0000000b-0000-4000-8000-00000000000b")
	bg  = context.Background()
)

// idOf is md5(ws || tag)::uuid of seedSQL.
func idOf(ws uuid.UUID, tag string) uuid.UUID {
	sum := md5.Sum([]byte(ws.String() + tag))
	u, _ := uuid.FromBytes(sum[:])
	return u
}

const atomsSQL = `INSERT INTO permission_atoms (atom, kind, allowed_member_types, applicable_scopes, api_scope, audit_level, since_version) VALUES
 ('issue.read', 'static', '{internal,customer,guest}', '{workspace,team}', 'read', 'none', '1.0'),
 ('issue.update', 'static', '{internal,customer}', '{workspace,team}', 'write', 'none', '1.0'),
 ('security.level.override', 'static', '{internal}', '{workspace}', 'admin', 'security', '1.0'),
 ('comment.create.internal', 'static', '{internal}', '{workspace}', 'write', 'none', '1.0')`

type rig struct {
	d   *testkit.TestDB
	dbh db.DB
	l   *authzcache.Loader
	rec *events
}

func newRig(t *testing.T, mod func(*authzcache.Config)) *rig {
	t.Helper()
	d := testkit.NewDB(t)
	d.OwnerExec(t, atomsSQL)
	for _, ws := range []uuid.UUID{wsA, wsB} {
		d.OwnerExec(t, strings.ReplaceAll(seedSQL, ":WS:", ws.String()))
	}
	dbh, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dbh.Close)
	r := &rig{d: d, dbh: dbh, rec: &events{}}
	cfg := authzcache.Config{Clock: clock.System(), Metrics: r.rec}
	if mod != nil {
		mod(&cfg)
	}
	if r.l, err = authzcache.New(cfg); err != nil {
		t.Fatal(err)
	}
	return r
}

func actorCtx(ws, user uuid.UUID, mt string) context.Context {
	return reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: ws, UserID: user, MemberType: reqctx.MemberType(mt), ActorType: "user"})
}

// read runs fn in a read-only tenant transaction of ws as user (what a GET handler gets).
func (r *rig) read(t testing.TB, ws, user uuid.UUID, fn func(ctx context.Context, q db.Querier)) {
	t.Helper()
	if err := r.dbh.Read(actorCtx(ws, user, "internal"), func(ctx context.Context, q db.Querier) error { fn(ctx, q); return nil }); err != nil {
		t.Fatal(err)
	}
}

// write commits stmts in a read-write tenant transaction of ws as the owner member (the epoch triggers fire at commit).
func (r *rig) write(t testing.TB, ws uuid.UUID, stmts ...string) {
	t.Helper()
	err := r.dbh.WithTx(actorCtx(ws, idOf(ws, "own"), "internal"), db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s, ws); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
