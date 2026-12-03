//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var userU, userV = uuid.MustParse("00000000-0000-0000-0000-0000000000c1"), uuid.MustParse("00000000-0000-0000-0000-0000000000c2")

// inTx runs f in a transaction of conn c whose context was opened for ws (the GUCs and db.TxInfo a WithTx callback sees), then commits.
func inTx(t testing.TB, c *pgx.Conn, ws uuid.UUID, f func(ctx context.Context, tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, ws); err != nil {
		t.Fatal(err)
	}
	f(db.WithTxInfo(ctx, db.TxInfo{Workspace: ws, Q: db.QuerierOfTx(tx)}), tx)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func bump(t testing.TB, c *pgx.Conn, ws uuid.UUID, ch authzepoch.Change) {
	t.Helper()
	inTx(t, c, ws, func(ctx context.Context, tx pgx.Tx) {
		if err := authzepoch.Bump(ctx, tx, ws, ch); err != nil {
			t.Fatal(err)
		}
	})
}

// pair is what app.set_context returns for (ws, user) in a transaction of its own.
func pair(t testing.TB, c *pgx.Conn, ws, user uuid.UUID) reqctx.Epochs {
	t.Helper()
	ctx := context.Background()
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var p reqctx.Epochs
	if err := tx.QueryRow(ctx, `SELECT roles_epoch, authz_epoch FROM app.set_context($1, $2, 'internal', 'user')`, ws, user).Scan(&p.Roles, &p.Subject); err != nil {
		t.Fatal(err)
	}
	return p
}

// The sentinel of U58 is replaced: the pair is real, per workspace and member, the same for both runtime roles that may call set_context.
func TestSetContextReturnsTheRealPair(t *testing.T) {
	e := setup(t)
	app, worker := e.conn(t, "draqen_app", "draqen"), e.conn(t, "draqen_worker", "draqen")
	if got := pair(t, app, wsA, userU); got != (reqctx.Epochs{}) {
		t.Fatalf("no row means not loaded (0, 0), got %+v", got)
	}
	bump(t, app, wsA, authzepoch.Change{Roles: true})
	if got := pair(t, app, wsA, userU); got != (reqctx.Epochs{Roles: 1}) {
		t.Fatalf("a role change moves only roles_epoch: %+v", got)
	}
	bump(t, app, wsA, authzepoch.Change{Subjects: []uuid.UUID{userV, userU}})
	bump(t, app, wsA, authzepoch.Change{Subjects: []uuid.UUID{userU}})
	for name, c := range map[string]*pgx.Conn{"draqen_app": app, "draqen_worker": worker} {
		if got := pair(t, c, wsA, userU); got != (reqctx.Epochs{Roles: 1, Subject: 2}) {
			t.Errorf("%s: user U %+v, want {1 2}", name, got)
		}
		if got := pair(t, c, wsA, userV); got != (reqctx.Epochs{Roles: 1, Subject: 1}) {
			t.Errorf("%s: user V %+v, want {1 1}: a group change bumps each member once", name, got)
		}
	}
	if got := pair(t, app, wsB, userU); got != (reqctx.Epochs{}) {
		t.Fatalf("workspace B has no epochs: %+v", got)
	}
	if got := pair(t, app, wsA, uuid.New()); got != (reqctx.Epochs{Roles: 1}) {
		t.Fatalf("a member without a row has the workspace epoch and 0: %+v", got)
	}
	bump(t, app, wsA, authzepoch.Change{Roles: true})
	if got := pair(t, app, wsA, userU); got != (reqctx.Epochs{Roles: 2, Subject: 2}) {
		t.Fatalf("a role change must not touch member rows: %+v", got)
	}
}

// A bump is part of its transaction: a rollback leaves the pair, a commit publishes it to the next transaction (not to one already running).
func TestBumpCommitsAndRollsBackWithItsTransaction(t *testing.T) {
	e := setup(t)
	app, other := e.conn(t, "draqen_app", "draqen"), e.conn(t, "draqen_worker", "draqen")
	ctx := context.Background()
	tx, _ := app.Begin(ctx)
	_, _ = tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA)
	if err := authzepoch.BumpRoles(db.WithTxInfo(ctx, db.TxInfo{Workspace: wsA, Q: db.QuerierOfTx(tx)}), tx, wsA); err != nil {
		t.Fatal(err)
	}
	if got := pair(t, other, wsA, userU); got.Roles != 0 {
		t.Fatalf("an uncommitted bump is visible to another transaction: %+v", got)
	}
	_ = tx.Rollback(ctx)
	if got := pair(t, other, wsA, userU); got.Roles != 0 {
		t.Fatalf("a rolled-back bump moved the epoch: %+v", got)
	}
	bump(t, app, wsA, authzepoch.Change{Roles: true})
	if got := pair(t, other, wsA, userU); got.Roles != 1 {
		t.Fatalf("a committed bump is not visible: %+v", got)
	}
}
