//go:build dbtest

package security

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// seed inserts one row through the real app path (the app pool under that tenant's GUC), never through the owner.
func seed(ctx context.Context, e env, ins, ws string) error {
	return seedStmt(ctx, e, stmt{sql: ins}, ws)
}

// seedStmt runs one seed: through the app role (a generated INSERT, or the definer call of its plan), or, for a table the app role
// deliberately cannot write, through the owner step with the context set in the same implicit transaction.
func seedStmt(ctx context.Context, e env, s stmt, ws string) error {
	if s.owner {
		return ownerAs(e, ws, strings.ReplaceAll(s.sql, "$1::uuid", "'"+ws+"'::uuid"))
	}
	return inTx(e.pool, ws, true, func(ctx context.Context, tx pgx.Tx) error {
		if s.fixed {
			var v any
			if err := tx.QueryRow(ctx, s.sql).Scan(&v); err != nil {
				return err
			}
			if b, ok := v.(bool); ok && !b {
				return errors.New("the definer call answered false: nothing was stored")
			}
			if n, ok := v.(int64); ok && n < 1 {
				return errors.New("the definer call answered a non-positive id")
			}
			return nil
		}
		_, err := tx.Exec(ctx, s.sql, ws)
		return err
	})
}

// tolerated: an integrity or value error of a generated row (check, unique, foreign key). It is not a policy refusal (42501).
func tolerated(err error) bool {
	s := state(err)
	return strings.HasPrefix(s, "23") || strings.HasPrefix(s, "22")
}
