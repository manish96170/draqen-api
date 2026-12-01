//go:build dbtest

package security

import (
	"bytes"
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// attacks are the cross-tenant statements of tenant B against the rows tenant A seeded. wantA and wantB are the rows each tenant owns.
// A refusal (42501) is a pass; any other error is a failure, never an empty result.
func attacks(e env, t table, seeded []string, wantA, wantB int, bad func(string, ...any), did func(string)) {
	refused := func(err error) bool { return err == nil || state(err) == "42501" }
	if t.Sel {
		did("read")
		copyCheck(e, t, wantB, bad)
		if n, err := count(e, wsB, "SELECT count(*) FROM "+t.q()+" WHERE workspace_id = $1", wsA); err != nil || n != 0 {
			bad("tenant B reads %d rows of tenant A (%s)", n, state(err))
		}
		if n, err := count(e, wsB, "SELECT count(*) FROM "+t.q()); err != nil || n != wantB {
			bad("tenant B sees %d rows, want exactly its own %d (%s)", n, wantB, state(err))
		}
	}
	if t.Upd {
		did("update")
		n, err := affected(e, wsB, "UPDATE "+t.q()+" SET workspace_id = workspace_id")
		if !refused(err) || n > int64(wantB) {
			bad("tenant B updated %d rows with no filter, owns %d (%s)", n, wantB, state(err))
		}
		if wantB > 0 {
			if _, err := affected(e, wsB, "UPDATE "+t.q()+" SET workspace_id = $1 WHERE workspace_id = $2", wsA, wsB); state(err) != "42501" {
				bad("moving a row to another tenant was not refused by WITH CHECK (%s)", state(err))
			}
		}
	}
	if t.Del {
		did("delete")
		n, err := affected(e, wsB, "DELETE FROM "+t.q())
		if !refused(err) || n > int64(wantB) {
			bad("tenant B deleted %d rows with no filter, owns %d (%s)", n, wantB, state(err))
		}
	}
	for _, q := range seeded {
		if t.Ins {
			did("insert")
			if err := inTx(e.pool, wsB, true, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, q, wsA); return err }); state(err) != "42501" {
				bad("foreign insert was not refused by WITH CHECK (%s)", state(err))
			}
		}
	}
	noPrivilege(e, t, bad, did)
	did("truncate")
	// RLS does not filter TRUNCATE: the app role must not hold the privilege, and the statement must be refused.
	err := inTx(e.pool, wsB, false, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, "TRUNCATE "+t.q()); return err })
	if t.Trunc || state(err) != "42501" {
		bad("app role can TRUNCATE (privilege %v, %s)", t.Trunc, state(err))
	}
	if t.Sel {
		if n, err := count(e, wsA, "SELECT count(*) FROM "+t.q()); err != nil || n != wantA {
			bad("tenant A rows changed after the attacks: %d, want %d (%s)", n, wantA, state(err))
		}
	}
}

// copyCheck: COPY ... TO goes through the same policies as SELECT, but it is its own protocol path; tenant B must get only its own rows.
func copyCheck(e env, t table, wantB int, bad func(string, ...any)) {
	var out bytes.Buffer
	err := inTx(e.pool, wsB, false, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Conn().PgConn().CopyTo(ctx, &out, "COPY (SELECT * FROM "+t.q()+") TO STDOUT")
		return err
	})
	if state(err) != "" && state(err) != "42501" {
		bad("COPY TO failed unexpectedly (%s)", state(err))
	} else if rows := strings.Count(out.String(), "\n"); err == nil && (rows > wantB || strings.Contains(out.String(), wsA)) {
		bad("COPY TO as tenant B returned %d rows, owns %d, or tenant A's workspace id", rows, wantB)
	}
}
