//go:build dbtest

package security

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// noContext: no, empty or malformed context fails closed. Zero rows or a RLS or uuid refusal is the only accepted outcome; a
// connection or any other error is a failure, because it proves nothing about isolation.
func noContext(e env, t table, ins stmt, bad func(string, ...any)) {
	for _, ws := range []string{none, "", "not-a-uuid"} {
		if t.Sel {
			if n, err := count(e, ws, "SELECT count(*) FROM "+t.q()); (err != nil && !deniedErr(err)) || n != 0 {
				bad("context %q reads %d rows (%s)", ws, n, state(err))
			}
		}
		ins.owner = false // whatever the seed path, the probe is the app role without a valid context
		err := inTx(e.pool, ws, false, func(ctx context.Context, tx pgx.Tx) error {
			if ins.fixed {
				_, err := tx.Exec(ctx, ins.sql)
				return err
			}
			_, err := tx.Exec(ctx, ins.sql, wsA)
			return err
		})
		if !deniedErr(err) {
			bad("insert without a valid context (%q) was not refused by RLS (%s)", ws, state(err))
		}
	}
}
