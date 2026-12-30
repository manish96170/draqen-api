package groups

import (
	"context"
	"testing"

	"github.com/manish96170/draqen-api/internal/identity/authzinv"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

var bg = context.Background()

type recEvents struct{ types []string }

func (r *recEvents) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	r.types = append(r.types, ev.Type)
	return nil
}

type recInv struct {
	begins int
	marks  []authzinv.Mark
}

func (r *recInv) Begin(context.Context, db.Tx) error { r.begins++; return nil }
func (r *recInv) Mark(_ context.Context, _ db.Tx, m authzinv.Mark) error {
	r.marks = append(r.marks, m)
	return nil
}

type rig struct {
	st  *fakeStore
	ev  *recEvents
	inv *recInv
	az  *testkit.Authorizer
	svc *Service
	gc  *fakeGrants
}

func newRig(t *testing.T) *rig {
	t.Helper()
	old := sameTx
	sameTx = func(_, _ db.Querier) bool { return true }
	t.Cleanup(func() { sameTx = old })
	r := &rig{gc: &fakeGrants{}, st: newStore(), ev: &recEvents{}, inv: &recInv{}, az: &testkit.Authorizer{}}
	var err error
	if r.svc, err = New(r.st, r.ev, r.az, r.inv, r.gc); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) run(t *testing.T, fn func(ctx context.Context, tx db.Tx) error) error {
	t.Helper()
	d := &testkit.DB{As: reqctx.Actor{WorkspaceID: wsA, UserID: adm, MemberType: "internal", ActorType: "user", ActorID: adm}}
	ctx := reqctx.WithActor(bg, d.As)
	return d.WithTx(ctx, db.TxOptions{}, fn)
}

func (r *rig) create(t *testing.T, in CreateInput) (g Group, err error) {
	t.Helper()
	err = r.run(t, func(ctx context.Context, tx db.Tx) (e error) { g, e = r.svc.Create(ctx, tx, in); return })
	return
}
