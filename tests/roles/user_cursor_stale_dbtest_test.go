//go:build dbtest

package roles

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/usercursor"
)

// U65-1: a context of a finished transaction (rolled back or committed) is refused, nothing is written by the transaction that now runs on the same
// connection, and a savepoint handle of the live transaction still works.
func TestUserCursorStaleContextOnReusedConnection(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for _, end := range []string{"rollback", "commit"} {
		c, u := e.conn(t, "draqen_app", "draqen"), uuid.New()
		first, err := c.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = first.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, wsA, u); err != nil {
			t.Fatal(err)
		}
		stale := db.WithTxInfo(ctx, db.TxInfo{Workspace: wsA, User: u, Q: db.QuerierOfTx(first)})
		if end == "rollback" {
			err = first.Rollback(ctx)
		} else {
			err = first.Commit(ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
		second, err := c.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = second.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, wsA, u); err != nil {
			t.Fatal(err)
		}
		n, err := usercursor.Bump(stale, second, wsA, u)
		if !errors.Is(err, usercursor.ErrTxMismatch) || n != 0 {
			t.Errorf("after %s: bump %d, %v, want ErrTxMismatch", end, n, err)
		}
		_ = second.Commit(ctx)
		if got := scalarOf(e, t, `SELECT count(*)::text FROM user_cursors WHERE workspace_id = $1 AND user_id = $2`, wsA, u); got != "0" {
			t.Errorf("after %s: the stale context wrote %s rows", end, got)
		}
	}
	u := uuid.New()
	err := cursorAs(t, e, "draqen_app", wsA, u, func(ctx context.Context, tx pgx.Tx) error {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err = usercursor.Bump(ctx, sp, wsA, u); err != nil {
			return err
		}
		return sp.Commit(ctx)
	})
	if err != nil || scalarOf(e, t, `SELECT seq::text FROM user_cursors WHERE workspace_id = $1 AND user_id = $2`, wsA, u) != "1" {
		t.Fatalf("a savepoint handle of the live transaction: %v", err)
	}
}
