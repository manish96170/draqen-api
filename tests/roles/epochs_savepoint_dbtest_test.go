//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// R2-B01: a bump rolled back with a savepoint leaves nothing in the transaction that could make the next bump a no-op: what a transaction raised is read
// from the rows (bumped_mark), which a rollback to a savepoint undoes with the update. Both epochs, nested savepoints, release, and a committed access change.
func TestBumpAfterASavepointRollbackStillMovesTheEpochs(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	ch := authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}}
	bump(t, app, wsA, ch) // committed: {1, 1}
	ctx := context.Background()
	cases := map[string][]string{
		"one savepoint":             {"SAVEPOINT a"},
		"nested, outer rolled back": {"SAVEPOINT a", "SAVEPOINT b"},
	}
	want := reqctx.Epochs{Roles: 2, Subject: 2}
	for name, open := range cases {
		tx, _ := app.Begin(ctx)
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA); err != nil {
			t.Fatal(err)
		}
		c := txCtxOf(tx, wsA)
		sp(t, tx, open...)
		if err := authzepoch.Bump(c, tx, wsA, ch); err != nil {
			t.Fatal(err)
		}
		sp(t, tx, "ROLLBACK TO a", "RELEASE a")
		if err := authzepoch.Bump(c, tx, wsA, ch); err != nil { // the revocation that survives is committed with this bump
			t.Fatalf("%s: %v", name, err)
		}
		if err := authzepoch.Bump(c, tx, wsA, ch); err != nil { // and a repeat is still skipped
			t.Fatalf("%s: repeat: %v", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if got := pair(t, app, wsA, userU); got != want {
			t.Errorf("%s: committed pair %+v, want %+v", name, got, want)
		}
		want = reqctx.Epochs{Roles: want.Roles + 1, Subject: want.Subject + 1}
	}
}

func sp(t *testing.T, tx pgx.Tx, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := tx.Exec(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// R2-M02: a pool in TxInfo is not a transaction; the bump would autocommit and survive the rollback of the intended transaction.
func TestPoolInTxInfoIsRejected(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, e.dsn("draqen_app", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	c := db.WithTxInfo(ctx, db.TxInfo{Workspace: wsA, Q: pool})
	if err := authzepoch.BumpRoles(c, pool, wsA); !errors.Is(err, authzepoch.ErrNoTxContext) {
		t.Fatalf("bump on a pool: %v", err)
	}
	if _, err := authzepoch.Read(c, pool, wsA, userU); !errors.Is(err, authzepoch.ErrNoTxContext) {
		t.Fatalf("read on a pool: %v", err)
	}
	if got := pair(t, e.conn(t, "draqen_app", "draqen"), wsA, userU); got.Roles != 0 {
		t.Fatalf("a pool bump reached the database: %+v", got)
	}
}
