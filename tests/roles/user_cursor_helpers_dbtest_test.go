//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/usercursor"
)

// cursorAs runs f in a transaction of role r's own connection after app.set_context(ws, u) (u may be nil: no user), then commits; an error of f rolls back.
func cursorAs(t testing.TB, e *env, role string, ws, u uuid.UUID, f func(ctx context.Context, tx pgx.Tx) error) error {
	t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, e.dsn(role, "draqen"))
	if err != nil {
		t.Fatalf("connect %s: %v", role, err)
	}
	defer func() { _ = c.Close(context.WithoutCancel(ctx)) }()
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var nu any
	if u != uuid.Nil {
		nu = u
	}
	if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, ws, nu); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := f(db.WithTxInfo(ctx, db.TxInfo{Workspace: ws, User: u, Q: db.QuerierOfTx(tx)}), tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

type bumpSpec struct {
	ws, u uuid.UUID
	n     int
}

// bumps bumps as draqen_app; a refusal comes back as a message (a mutated schema must fail a check, not abort the run).
func bumps(t testing.TB, e *env, steps ...bumpSpec) string {
	t.Helper()
	for _, s := range steps {
		err := cursorAs(t, e, "draqen_app", s.ws, s.u, func(ctx context.Context, tx pgx.Tx) error {
			for i := 0; i < s.n; i++ {
				if _, err := usercursor.Bump(ctx, tx, s.ws, s.u); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return "bump: " + err.Error()
		}
	}
	return ""
}

func cursorCount(t testing.TB, e *env, role string, ws, u uuid.UUID) (n int, err error) {
	err = cursorAs(t, e, role, ws, u, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM user_cursors`).Scan(&n)
	})
	return n, err
}

// cursorTry runs one statement in a savepoint and rolls it back: affected rows, or the SQLSTATE of the refusal.
func cursorTry(ctx context.Context, tx pgx.Tx, sql string, args ...any) (rows int64, state string) {
	_, _ = tx.Exec(ctx, `SAVEPOINT a`)
	defer func() { _, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT a`) }()
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return 0, sqlState(err)
	}
	return tag.RowsAffected(), ""
}
