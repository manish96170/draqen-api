//go:build dbtest

package fields_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

const seed = `
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U:', 'human', 'u@example.test', 'U', now());
INSERT INTO workspaces (id, slug, name, mode, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', 'cross_company', '{"v": 1}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO config_epochs (workspace_id) VALUES (':WS:');
`

func tid(s string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(s)) }

type rig struct {
	h   db.DB
	svc *fields.Service
	ws  uuid.UUID
	tdb *testkit.TestDB
}

func newRig(t *testing.T) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 12, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	w, w2, u := tid("ws"), tid("ws2"), tid("u")
	tdb.OwnerExec(t, strings.NewReplacer(":WS2:", w2.String(), ":WS:", w.String(), ":U:", u.String()).Replace("SELECT set_config('app.workspace_id', ':WS:', false);\n"+seed))
	s, err := fields.New(fields.Deps{Authz: &gate{}, Store: fields.PgStore{}, Bump: fields.PgBumper{}, Emit: &mem{}, Limits: &mem{}, Cursors: sealer{}})
	if err != nil {
		t.Fatal(err)
	}
	return &rig{h: h, svc: s, ws: w, tdb: tdb}
}

func (r *rig) act() reqctx.Actor {
	return reqctx.Actor{WorkspaceID: r.ws, UserID: tid("u"), ActorID: tid("u"), MemberType: "internal", ActorType: "user"}
}

func (r *rig) tx(fn func(context.Context, db.Tx) error) error {
	ctx := reqctx.WithActor(context.Background(), r.act())
	return r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws}, fn)
}

func (r *rig) create(key string) error {
	return r.tx(func(ctx context.Context, tx db.Tx) error {
		_, err := r.svc.Create(ctx, tx, r.act(), fields.CreateInput{Key: key, Type: "text", NameI18n: name()})
		return err
	})
}

func TestCreateAgainstRealTables(t *testing.T) {
	r := newRig(t)
	if err := r.create("env"); err != nil {
		t.Fatal(err)
	}
	if err := r.create("env"); err == nil {
		t.Fatal("duplicate key accepted")
	}
	var id uuid.UUID
	err := r.tx(func(ctx context.Context, tx db.Tx) error {
		p, err := r.svc.List(ctx, tx, r.act(), fields.ListQuery{Kind: "custom", First: 10})
		if err == nil && len(p.Nodes) == 1 {
			id = *p.Nodes[0].ID
		}
		return err
	})
	if err != nil || id == uuid.Nil {
		t.Fatalf("list %v", err)
	}
	// archive keeps the key reserved
	if err = r.tx(func(ctx context.Context, tx db.Tx) error { _, err := r.svc.Archive(ctx, tx, r.act(), id); return err }); err != nil {
		t.Fatal(err)
	}
	if err = r.create("env"); err == nil {
		t.Fatal("archived key reused")
	}
	// another workspace does not see the field
	other := reqctx.Actor{WorkspaceID: tid("ws2"), UserID: tid("u"), ActorID: tid("u"), MemberType: "internal", ActorType: "user"}
	err = r.h.WithTx(reqctx.WithActor(context.Background(), other), db.TxOptions{Workspace: tid("ws2")}, func(ctx context.Context, tx db.Tx) error {
		_, err := r.svc.Get(ctx, tx, other, id)
		return err
	})
	if err == nil {
		t.Fatal("cross-workspace read")
	}
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+r.ws.String()+"', false); SELECT 1/(CASE WHEN (SELECT fields_epoch FROM config_epochs WHERE workspace_id = '"+r.ws.String()+"') >= 3 THEN 1 ELSE 0 END)")
}

func TestLimitRace(t *testing.T) {
	r := newRig(t)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = r.create("race_" + string(rune('a'+i)))
		}(i)
	}
	wg.Wait()
	n := 0
	_ = r.tx(func(ctx context.Context, tx db.Tx) error {
		var err error
		n, err = fields.PgStore{}.CountLive(ctx, tx, r.ws)
		return err
	})
	if n != 6 {
		t.Fatalf("live fields %d, want 6 (all distinct keys)", n)
	}
}
