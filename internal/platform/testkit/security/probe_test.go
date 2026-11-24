//go:build dbtest

package security

import (
	"context"
	"fmt"
	"strings"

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

// seed inserts one row through the real app path (the app pool under that tenant's GUC), never through the owner.
func seed(ctx context.Context, e env, ins, ws string) error {
	return inTx(e.pool, ws, true, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, ins, ws); return err })
}

// tolerated: an integrity or value error of a generated row (check, unique, foreign key). It is not a policy refusal (42501).
func tolerated(err error) bool {
	s := state(err)
	return strings.HasPrefix(s, "23") || strings.HasPrefix(s, "22")
}

// probeResult says how a table was covered: behaviourally (rows of both tenants), or default-denied (a policy-less partition).
type probeResult struct {
	fails  []string
	denied bool
}

// probe runs the behavioural checks of one tenant table: it inserts rows of several shapes for both tenants through the app role, then
// reads, updates, deletes, truncates and inserts as the other tenant. A seed that fails where it must work is a failure, never a skip.
func probe(ctx context.Context, e env, t table) (r probeResult) {
	bad := func(f string, a ...any) { r.fails = append(r.fails, t.full()+": "+fmt.Sprintf(f, a...)) }
	cols, err := columnsOf(ctx, e, t)
	var ins []string
	for s := 0; err == nil && s < shapes; s++ {
		var q string
		if q, err = insertSQL(cols, t, t.tsFor(), s); err == nil && (s == 0 || q != ins[0]) {
			ins = append(ins, q)
		}
	}
	if err != nil {
		bad("uncovered tenant table (generate failed or list it in deferred with a reason): %v", err)
		return r
	}
	var a0, b0 int // rows the tenants already own (a sample module may be seeded)
	if t.Sel {
		var errA, errB error
		a0, errA = count(e, wsA, "SELECT count(*) FROM "+t.q())
		b0, errB = count(e, wsB, "SELECT count(*) FROM "+t.q())
		if errA != nil || errB != nil {
			bad("baseline read failed (%s %s)", state(errA), state(errB))
			return r
		}
	}
	var seeded []string
	okA, okB := 0, 0
	for i, q := range ins {
		if err := seed(ctx, e, q, wsA); err != nil {
			switch {
			case i == 0 && t.Part && len(t.Policies) == 0 && state(err) == "42501":
				r.denied = true
				bad2 := denyProbe(e, t)
				r.fails = append(r.fails, bad2...)
				return r
			case i == 0 || !tolerated(err):
				bad("cannot seed shape %d through the app role (%s): uncovered, fix the fixture or list it in deferred", i, state(err))
			}
			continue
		}
		okA++
		seeded = append(seeded, q)
		if err := seed(ctx, e, q, wsB); err == nil {
			okB++
		} else if i == 0 || !tolerated(err) {
			bad("tenant B cannot insert its own row of shape %d (%s) although tenant A could", i, state(err))
		}
	}
	noContext(e, t, ins[0], bad)
	attacks(e, t, seeded, a0+okA, b0+okB, bad)
	return r
}

// denyProbe: a policy-less partition must deny every direct row access.
func denyProbe(e env, t table) (f []string) {
	if !t.Sel {
		return nil
	}
	for _, ws := range []string{wsA, wsB} {
		if n, err := count(e, ws, "SELECT count(*) FROM "+t.q()); (err != nil && state(err) != "42501") || n != 0 {
			f = append(f, fmt.Sprintf("%s: default-denied partition returned %d rows (%s)", t.full(), n, state(err)))
		}
	}
	return f
}

// noContext: no, empty or malformed context fails closed.
func noContext(e env, t table, ins string, bad func(string, ...any)) {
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
}
