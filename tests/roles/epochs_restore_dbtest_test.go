//go:build dbtest

package roles

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// R3-M01: the mark of a row says which transaction of THIS server run raised it (start time of the server process plus the 64-bit transaction id), so a
// mark brought in by a dump and restore, or by a replica from another cluster, never equals the mark of a current transaction even when the transaction
// ids coincide. Simulated here the way the review did it: the owner rewrites the marks to a foreign run with the same transaction id.
func TestMarksFromAnotherServerRunNeverSkipABump(t *testing.T) {
	e := setup(t)
	app, su := e.conn(t, "draqen_app", "draqen"), e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	bump(t, app, wsA, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}}) // committed {1, 1}
	tx, _ := app.Begin(ctx)
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA); err != nil {
		t.Fatal(err)
	}
	var mark string
	if err := tx.QueryRow(ctx, `SELECT ops.authz_txmark()`).Scan(&mark); err != nil {
		t.Fatal(err)
	}
	_, xid, _ := strings.Cut(mark, ":")
	for _, q := range []string{`ALTER TABLE authz_epochs DISABLE TRIGGER epoch_must_grow`, `UPDATE authz_epochs SET bumped_mark = '1.5:` + xid + `'`, `ALTER TABLE authz_epochs ENABLE TRIGGER epoch_must_grow`} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := authzepoch.Bump(txCtxOf(tx, wsA), tx, wsA, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := pair(t, app, wsA, userU); got != (reqctx.Epochs{Roles: 2, Subject: 2}) {
		t.Fatalf("a mark of another server run with this transaction id skipped the bump: %+v", got)
	}
}

// R3-M03: q must be the transaction of the ctx; a savepoint handle of it is that transaction.
func TestBumpOnAnotherTransactionIsRefused(t *testing.T) {
	e := setup(t)
	a, b := openPair(t, e)
	ctx := context.Background()
	if err := authzepoch.BumpRoles(txCtxOf(b, wsA), a, wsA); !errors.Is(err, authzepoch.ErrTxMismatch) {
		t.Fatalf("a bump on transaction A with the context of B: %v", err)
	}
	sub, err := b.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := authzepoch.BumpRoles(txCtxOf(b, wsA), sub, wsA); err != nil {
		t.Fatalf("a savepoint handle of the transaction: %v", err)
	}
	_ = sub.Rollback(ctx)
	_ = a.Rollback(ctx)
	if err := b.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := pair(t, e.conn(t, "draqen_worker", "draqen"), wsA, userU); got.Roles != 0 {
		t.Fatalf("a savepoint bump that was rolled back moved the epoch: %+v", got)
	}
	var _ pgx.Tx = sub
}
