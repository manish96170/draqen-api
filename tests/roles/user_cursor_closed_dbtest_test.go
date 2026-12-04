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

func cursorRows(e *env, t testing.TB, u uuid.UUID) string {
	return scalarOf(e, t, `SELECT count(*)::text FROM user_cursors WHERE workspace_id = $1 AND user_id = $2`, wsA, u)
}

// U65-R2-1: the supplied querier is an ended transaction or savepoint while the context's transaction is live (both directions of connection reuse).
// The call is refused with ErrTxMismatch and the live transaction commits no cursor row.
func TestUserCursorClosedSuppliedQuerier(t *testing.T) {
	e := setup(t)
	endedTransactions(t, e)
	endedSavepoints(t, e)
	liveSavepoint(t, e)
}

func endedTransactions(t *testing.T, e *env) {
	ctx := context.Background()
	for _, end := range []string{"rollback", "commit"} {
		c, u := e.conn(t, "draqen_app", "draqen"), uuid.New()
		first, err := c.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if end == "rollback" {
			err = first.Rollback(ctx)
		} else {
			err = first.Commit(ctx)
		}
		second, err2 := c.Begin(ctx)
		if err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		if _, err = second.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, wsA, u); err != nil {
			t.Fatal(err)
		}
		live := db.WithTxInfo(ctx, db.TxInfo{Workspace: wsA, User: u, Q: db.QuerierOfTx(second)})
		if n, err := usercursor.Bump(live, first, wsA, u); !errors.Is(err, usercursor.ErrTxMismatch) || n != 0 {
			t.Errorf("after %s: bump with the ended transaction: %d, %v", end, n, err)
		}
		if err := second.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if got := cursorRows(e, t, u); got != "0" {
			t.Errorf("after %s: the live transaction committed %s rows", end, got)
		}
	}
}

func endedSavepoints(t *testing.T, e *env) {
	for _, end := range []string{"rollback", "release"} {
		u := uuid.New()
		err := cursorAs(t, e, "draqen_app", wsA, u, func(ctx context.Context, tx pgx.Tx) error {
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			if end == "rollback" {
				err = sp.Rollback(ctx)
			} else {
				err = sp.Commit(ctx)
			}
			if err != nil {
				return err
			}
			if n, err := usercursor.Bump(ctx, sp, wsA, u); !errors.Is(err, usercursor.ErrTxMismatch) || n != 0 {
				t.Errorf("%s savepoint: bump %d, %v", end, n, err)
			}
			return nil
		})
		if err != nil || cursorRows(e, t, u) != "0" {
			t.Errorf("%s savepoint: %v, rows %s", end, err, cursorRows(e, t, u))
		}
	}
}

func liveSavepoint(t *testing.T, e *env) {
	u := uuid.New() // a live savepoint works and its rollback undoes the bump
	err := cursorAs(t, e, "draqen_app", wsA, u, func(ctx context.Context, tx pgx.Tx) error {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if n, err := usercursor.Bump(ctx, sp, wsA, u); err != nil || n != 1 {
			t.Errorf("live savepoint: %d, %v", n, err)
		}
		return sp.Rollback(ctx)
	})
	if err != nil || cursorRows(e, t, u) != "0" {
		t.Errorf("live savepoint rollback: %v, rows %s", err, cursorRows(e, t, u))
	}
}
