//go:build dbtest

package authzinv_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/identity/authzinv"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

func id(n byte) uuid.UUID { return uuid.UUID{15: n} }

var (
	wsA, wsB = id(1), id(2)
	u1, u2   = id(11), id(12)
	bg       = context.Background()
)

func catalogue(typ string) (events.CatEvent, bool) {
	e, ok := eventcat.Lookup(typ)
	if !ok {
		return events.CatEvent{}, false
	}
	return events.CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: e.Audit, Topics: e.Topics}, true
}

type rig struct {
	d *testkit.TestDB
	h db.DB
}

func newRig(t *testing.T) *rig {
	t.Helper()
	d := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: d.DSN(), PoolMax: 16, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return &rig{d: d, h: h}
}

func (r *rig) tx(ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	ctx := reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: ws, UserID: u1, MemberType: "internal", ActorType: "user", ActorID: u1})
	return r.h.WithTx(events.WithDeps(ctx, events.Deps{Catalogue: catalogue}), db.TxOptions{}, fn)
}

// count runs a count query as the schema owner under the tenant GUC.
func (r *rig) count(t *testing.T, q string, ws uuid.UUID) int {
	t.Helper()
	cn := r.d.OwnerConn(t)
	if _, err := cn.Exec(bg, "SELECT set_config('app.workspace_id', $1, false)", ws.String()); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := cn.QueryRow(bg, q, ws).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const (
	qEpoch  = `SELECT coalesce(max(authz_epoch), 0) FROM authz_epochs WHERE workspace_id = $1 AND subject_id = '00000000-0000-0000-0000-000000000000'`
	qMember = `SELECT coalesce(max(authz_epoch), 0) FROM authz_epochs WHERE workspace_id = $1 AND subject_id <> '00000000-0000-0000-0000-000000000000'`
	qEvents = `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'authz.invalidated'`
	qSys    = `SELECT count(*) FROM change_log WHERE workspace_id = $1 AND entity_type = 'authz' AND 'sys' = ANY(channels)`
)

func mark(ctx context.Context, tx db.Tx, n int, m authzinv.Mark) error {
	for i := 0; i < n; i++ {
		if err := authzinv.MarkDirty(ctx, tx, m); err != nil {
			return err
		}
	}
	return nil
}
