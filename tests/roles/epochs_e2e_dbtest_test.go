//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func openDB(t *testing.T, e *env) db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), db.Config{Mode: "pg", Profile: db.ProfileTest, AppDSN: e.dsn("draqen_app", "draqen")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// F00-U66 acceptance: a revocation committed between two transactions of one request is effective in the second. Real db.WithTx, real
// app.set_context, the epochs written by authzepoch in a committing transaction of another request; the cache is the testkit authorizer (read-only transactions, as the engine caches only those), keyed
// by the pair of db.TxInfo exactly like the engine (authz load.go: a hit needs an equal pair, a zero pair is never stored).
func TestRevocationBetweenTwoTransactionsOfOneRequest(t *testing.T) {
	e := setup(t)
	d := openDB(t, e)
	m := &testkit.Members{}
	a := &testkit.Authorizer{Members: m}
	actor := reqctx.Actor{WorkspaceID: wsA, UserID: userU, MemberType: "internal", ActorType: "user"}
	ctx := reqctx.WithActor(context.Background(), actor)
	can := func() (bool, reqctx.Epochs) {
		var ok bool
		var ep reqctx.Epochs
		if err := d.Read(ctx, func(c context.Context, _ db.Querier) error {
			ti, _ := db.TxInfoFrom(c)
			if ti.Writes {
				t.Error("a Read transaction must not be marked as writing")
			}
			ep = ti.Epochs
			dec, err := a.Can(c, actor, "issue.update", authz.Scope{})
			ok = dec.Allow
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return ok, ep
	}
	if err := d.WithTx(ctx, db.TxOptions{}, func(c context.Context, tx db.Tx) error {
		return authzepoch.Bump(c, tx, wsA, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}})
	}); err != nil {
		t.Fatal(err)
	}
	ok1, ep1 := can()
	ok1b, _ := can()
	if !ok1 || !ok1b || a.Loads() != 1 || ep1 != (reqctx.Epochs{Roles: 1, Subject: 1}) {
		t.Fatalf("same pair must be served from the cache: allow=%v,%v loads=%d pair=%+v", ok1, ok1b, a.Loads(), ep1)
	}
	m.Revoke(wsA, userU, "issue.update")
	if err := d.WithTx(reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: wsA, UserID: userV, MemberType: "internal", ActorType: "user"}), db.TxOptions{},
		func(c context.Context, tx db.Tx) error { return authzepoch.BumpSubjects(c, tx, wsA, userU) }); err != nil {
		t.Fatal(err)
	}
	ok2, ep2 := can()
	if ok2 || ep2 != (reqctx.Epochs{Roles: 1, Subject: 2}) || a.Loads() != 2 {
		t.Fatalf("the revocation committed between the transactions is not effective: allow=%v pair=%+v loads=%d", ok2, ep2, a.Loads())
	}
}

// Epochs are state of the transaction: a bump inside the transaction is seen by authzepoch.Read at once but not by the pair the transaction began with.
func TestPairOfTheTransactionIsFixedAtItsStart(t *testing.T) {
	e := setup(t)
	d := openDB(t, e)
	ctx := reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: wsA, UserID: userU, MemberType: "internal", ActorType: "user"})
	_ = d.WithTx(ctx, db.TxOptions{}, func(c context.Context, tx db.Tx) error {
		ti, _ := db.TxInfoFrom(c)
		if !ti.Writes {
			t.Error("WithTx without ReadOnly must be marked as writing")
		}
		if ti.Epochs != (reqctx.Epochs{}) {
			t.Errorf("start %+v", ti.Epochs)
		}
		if err := authzepoch.Bump(c, tx, wsA, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}}); err != nil {
			t.Fatal(err)
		}
		now, err := authzepoch.Read(c, tx, wsA, userU)
		if err != nil || now != (reqctx.Epochs{Roles: 1, Subject: 1}) || now == ti.Epochs {
			t.Errorf("read after bump %+v %v; must differ from the start pair so nothing is cached under it", now, err)
		}
		return nil
	})
}
