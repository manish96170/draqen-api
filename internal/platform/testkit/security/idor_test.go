//go:build dbtest

package security

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type outcome struct {
	rows  int64
	state string
}

// TestIDORMatrix: for every sample table and operation, asking as tenant B for tenant A's id is indistinguishable from asking for an id
// that does not exist (12-api-conventions: hidden equals absent), and the owner of the id still gets its row (the control is not vacuous).
func TestIDORMatrix(t *testing.T) {
	w := newWorld(t)
	ops := map[string]string{
		"get":    `SELECT id FROM public.%s WHERE id = $1`,
		"list":   `SELECT id FROM public.%s WHERE id = $1 OR id = $1`,
		"update": `UPDATE public.%s SET title = 'idor' WHERE id = $1`,
		"delete": `DELETE FROM public.%s WHERE id = $1`,
	}
	run := func(ws, op, table, id string) (o outcome) {
		err := inTx(w.e.pool, ws, false, func(ctx context.Context, tx pgx.Tx) error {
			q := sprintfTable(ops[op], table)
			if op == "get" || op == "list" {
				rows, err := tx.Query(ctx, q, id)
				if err != nil {
					return err
				}
				for rows.Next() {
					o.rows++
				}
				rows.Close()
				return rows.Err()
			}
			tag, err := tx.Exec(ctx, q, id)
			o.rows = tag.RowsAffected()
			return err
		})
		o.state = state(err)
		return o
	}
	for _, table := range moduleTables {
		for op := range ops {
			foreign := run(wsB, op, table, w.idA[table])
			absent := run(wsB, op, table, uuid.NewString())
			if foreign != absent || foreign.rows != 0 || foreign.state != "" {
				t.Errorf("%s %s: foreign id gives %+v, absent id gives %+v; both must be zero rows and no error", table, op, foreign, absent)
			}
			if own := run(wsA, op, table, w.idA[table]); own.rows != 1 || own.state != "" {
				t.Errorf("%s %s: the owner of the id gets %+v, want 1 row (vacuous control)", table, op, own)
			}
			// the deleted and updated rows of the owner are restored by re-seeding is unnecessary: attacks ran in rolled-back transactions
		}
	}
}
