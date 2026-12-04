//go:build dbtest

package settings_test

import (
	"context"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/settings"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var (
	wsA   = uuid.MustParse("0000000a-0000-4000-8000-00000000000a")
	wsB   = uuid.MustParse("0000000b-0000-4000-8000-00000000000b")
	admin = uuid.MustParse("00000002-0000-4000-8000-000000000002")
	t0    = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	bg    = context.Background()
)

type rig struct {
	d   *testkit.TestDB
	dbh db.DB
	eng *settings.Engine
	reg settings.Registry
	clk *clock.FakeClock
}

func catalogue(typ string) (events.CatEvent, bool) {
	switch typ {
	case "setting.updated", "setting.locked", "setting.unlocked":
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "V", Ordering: "W", Audit: true}, true
	}
	return events.CatEvent{}, false
}

func newRig(t *testing.T, mod func(*settings.Deps)) *rig {
	t.Helper()
	files := fstest.MapFS{}
	for _, f := range []string{"example.json", "extra.json"} {
		b, err := os.ReadFile("testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		files[f] = &fstest.MapFile{Data: b}
	}
	reg, err := settings.Load(files)
	if err != nil {
		t.Fatal(err)
	}
	d := testkit.NewDB(t)
	dbh, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dbh.Close)
	r := &rig{d: d, dbh: dbh, reg: reg, clk: clock.Fake(t0)}
	deps := settings.Deps{Registry: reg, Clock: r.clk}
	if mod != nil {
		mod(&deps)
	}
	if r.eng, err = settings.New(deps); err != nil {
		t.Fatal(err)
	}
	r.syncAs(t, reg, t0) // as the owner (draqen_migrate), the deploy-time path; the tenant role is granted nothing
	return r
}

func (r *rig) ctx(ws uuid.UUID) context.Context {
	c := reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: ws, UserID: admin, MemberType: "internal", ActorType: "user"})
	return events.WithDeps(c, events.Deps{Catalogue: catalogue})
}

// syncAs runs SyncAs in one transaction of the schema owner connection and commits it.
func (r *rig) syncAs(t *testing.T, reg settings.Registry, at time.Time) settings.SyncResult {
	t.Helper()
	tx, err := r.d.OwnerConn(t).Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	res, err := settings.SyncAs(bg, tx, reg, at)
	if err != nil {
		_ = tx.Rollback(bg)
		t.Fatal(err)
	}
	if err := tx.Commit(bg); err != nil {
		t.Fatal(err)
	}
	return res
}

func (r *rig) tx(ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	return r.dbh.WithTx(r.ctx(ws), db.TxOptions{}, fn)
}

func (r *rig) read(ws uuid.UUID, key settings.Key, c settings.Context) (res settings.Resolved, err error) {
	err = r.dbh.Read(r.ctx(ws), func(ctx context.Context, q db.Querier) error {
		res, err = r.eng.Resolve(ctx, q, ws, key, c)
		return err
	})
	return res, err
}

func (r *rig) set(ws uuid.UUID, key settings.Key, v string) error {
	return r.tx(ws, func(ctx context.Context, tx db.Tx) error {
		return r.eng.Set(ctx, tx, ws, key, settings.Source{Scope: "workspace", ID: ws}, []byte(v), admin)
	})
}
