//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
)

func countAs(tx pgx.Tx) (n int, state string) {
	ctx := context.Background()
	_, _ = tx.Exec(ctx, `SAVEPOINT u96c`)
	defer func() { _, _ = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT u96c`) }()
	err := tx.QueryRow(ctx, `SELECT count(*) FROM settings`).Scan(&n)
	return n, sqlState(err)
}

func gucStatesCheck(e *env, t testing.TB) string {
	var bad string
	for _, c := range []struct {
		state string
		want  int
	}{{"", 0}, {"empty", 0}, {wsA.String(), 1}, {wsB.String(), 1}} {
		tx, done := inRole(e, t, "draqen_app", c.state)
		if n, st := countAs(tx); n != c.want || st != "" {
			bad += fmt.Sprintf("app under %q reads %d rows (%s), want %d; ", c.state, n, st, c.want)
		}
		if c.want == 1 {
			var foreign int
			_ = tx.QueryRow(context.Background(), `SELECT count(*) FROM settings WHERE workspace_id <> $1`, c.state).Scan(&foreign)
			if foreign != 0 {
				bad += "foreign rows visible; "
			}
		}
		done()
		tx, done = inRole(e, t, "draqen_system", c.state)
		if _, st := countAs(tx); st != "42501" {
			bad += fmt.Sprintf("system under %q: SELECT state %q, want 42501; ", c.state, st)
		}
		done()
	}
	return bad
}
