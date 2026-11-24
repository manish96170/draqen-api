//go:build dbtest

package security

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

var wsA, wsB = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"

func count(e env, ws, q string, args ...any) (n int, err error) {
	err = inTx(e.pool, ws, false, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, q, args...).Scan(&n)
	})
	return
}

func affected(e env, ws, q string, args ...any) (n int64, err error) {
	err = inTx(e.pool, ws, false, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, q, args...)
		n = tag.RowsAffected()
		return err
	})
	return
}

// seed inserts one row per tenant through the real app path (the app pool under that tenant's GUC), never through the owner.
func seed(ctx context.Context, e env, ins, ws string) error {
	return inTx(e.pool, ws, true, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, ins, ws); return err })
}

// probe runs the behavioural checks of one tenant table and returns its failures (empty: isolated).
func probe(ctx context.Context, e env, t table) (fails []string) {
	bad := func(f string, a ...any) { fails = append(fails, t.full()+": "+fmt.Sprintf(f, a...)) }
	ins, err := insertSQL(ctx, e, t, t.tsFor())
	if err != nil {
		return []string{"uncovered tenant table (generate failed or list it in deferred with a reason): " + err.Error()}
	}
	var a0, b0 int // rows the tenants already own (a sample module may be seeded)
	if t.Sel {
		a0, _ = count(e, wsA, "SELECT count(*) FROM "+t.q())
		b0, _ = count(e, wsB, "SELECT count(*) FROM "+t.q())
	}
	seeded := false
	if err := seed(ctx, e, ins, wsA); err != nil {
		if !t.Part || state(err) != "42501" {
			return []string{fmt.Sprintf("%s: cannot seed through the app role (%s): uncovered, fix the fixture or list it in deferred", t.full(), state(err))}
		}
	} else if seed(ctx, e, ins, wsB) == nil {
		seeded = true
	}
	// no context, empty context, malformed context: fail closed
	for _, ws := range []string{none, "", "not-a-uuid"} {
		if t.Sel {
			if n, err := count(e, ws, "SELECT count(*) FROM "+t.q()); err == nil && n != 0 {
				bad("context %q reads %d rows", ws, n)
			}
		}
		if err := inTx(e.pool, ws, false, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, ins, wsA); return err }); err == nil {
			bad("insert without a valid context (%q) succeeded", ws)
		}
	}
	if seeded {
		attacks(e, t, ins, a0, b0, bad)
	}
	return fails
}

// attacks are the cross-tenant statements of tenant B against the rows tenant A seeded.
func attacks(e env, t table, ins string, a0, b0 int, bad func(string, ...any)) {
	if t.Sel {
		if n, _ := count(e, wsB, "SELECT count(*) FROM "+t.q()+" WHERE workspace_id = $1", wsA); n != 0 {
			bad("tenant B reads %d rows of tenant A", n)
		}
		if n, err := count(e, wsB, "SELECT count(*) FROM "+t.q()); err != nil || n != b0+1 {
			bad("tenant B sees %d rows, want exactly its own %d (%s)", n, b0+1, state(err))
		}
	}
	if t.Upd {
		if n, _ := affected(e, wsB, "UPDATE "+t.q()+" SET workspace_id = workspace_id WHERE workspace_id = $1", wsA); n != 0 {
			bad("tenant B updated %d rows of tenant A", n)
		}
		if _, err := affected(e, wsB, "UPDATE "+t.q()+" SET workspace_id = $1 WHERE workspace_id = $2", wsA, wsB); state(err) != "42501" {
			bad("moving a row to another tenant was not refused by WITH CHECK (%s)", state(err))
		}
	}
	if t.Del {
		if n, _ := affected(e, wsB, "DELETE FROM "+t.q()+" WHERE workspace_id = $1", wsA); n != 0 {
			bad("tenant B deleted %d rows of tenant A", n)
		}
	}
	if t.Ins {
		if err := inTx(e.pool, wsB, true, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, ins, wsA); return err }); state(err) != "42501" {
			bad("foreign insert was not refused by WITH CHECK (%s)", state(err))
		}
	}
	if t.Sel {
		if n, _ := count(e, wsA, "SELECT count(*) FROM "+t.q()); n != a0+1 {
			bad("tenant A rows changed after the attacks: %d, want %d", n, a0+1)
		}
	}
}
