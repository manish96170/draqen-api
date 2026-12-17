//go:build dbtest

package category_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var bg = context.Background()

func wsID(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb05/"+tag)) }

const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
`

func catalogue(typ string) (events.CatEvent, bool) {
	switch typ {
	case "kb_category.created", "kb_category.updated", "kb_category.deleted":
		return events.CatEvent{Type: typ, Visibility: "customer", Idempotency: "V", Ordering: "W"}, true
	}
	return events.CatEvent{}, false
}

type rig struct {
	tdb  *testkit.TestDB
	h    db.DB
	svc  *category.Service
	auth *testkit.Authorizer
	ctx  context.Context
	seq  atomic.Int64
}

func newRig(t *testing.T, workspaces ...uuid.UUID) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{tdb: tdb, h: h, auth: &testkit.Authorizer{}}
	r.ctx = events.WithDeps(bg, events.Deps{Catalogue: catalogue})
	r.svc, err = category.New(h, r.auth, category.PgStore{}, func() uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte{byte(r.seq.Add(1))}) })
	if err != nil {
		t.Fatal(err)
	}
	for _, ws := range workspaces {
		tdb.OwnerExec(t, strings.ReplaceAll(seedTmpl, ":WS:", ws.String()))
	}
	return r
}

func actor(ws uuid.UUID) reqctx.Actor {
	u := uuid.NewSHA1(uuid.NameSpaceOID, []byte("kb05/user"))
	return reqctx.Actor{WorkspaceID: ws, UserID: u, ActorID: u, MemberType: "internal", ActorType: "user"}
}

func (r *rig) create(t *testing.T, ws uuid.UUID, name string, parent *uuid.UUID) kb.Category {
	t.Helper()
	c, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: name, ParentID: parent})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return c
}

func (r *rig) count(t *testing.T, ws uuid.UUID, sql string, args ...any) (n int) {
	t.Helper()
	err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, sql, args...).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *rig) events(t *testing.T, ws uuid.UUID, typ string) int {
	t.Helper()
	var n int
	cn := r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := cn.QueryRow(bg, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = $2`, ws, typ).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *rig) redirect(t *testing.T, ws uuid.UUID, old string) (target uuid.UUID) {
	t.Helper()
	err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT target_id FROM kb_slug_redirects WHERE workspace_id = $1 AND language = 'en' AND old_path = $2 AND target_type = 'category'`, ws, old).Scan(&target)
	})
	if err != nil {
		return uuid.Nil
	}
	return target
}

func (r *rig) get(t *testing.T, ws uuid.UUID, id uuid.UUID) (path string, depth int) {
	t.Helper()
	err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT path, depth FROM kb_categories WHERE workspace_id = $1 AND id = $2`, ws, id).Scan(&path, &depth)
	})
	if err != nil {
		t.Fatal(err)
	}
	return path, depth
}
