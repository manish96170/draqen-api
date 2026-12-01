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
			_, err := tx.Exec(ctx, s.sql)
			return err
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

// probe runs the behavioural checks of one tenant table: it inserts rows of several shapes for both tenants through the app role (for a
// partitioned parent also one row routed into every child), then reads, copies, updates, deletes, truncates and inserts as the other
// tenant. A seed that fails where it must work is a failure, never a skip; an error is a pass only where the denial is the expectation.
func probe(ctx context.Context, e env, t table, kids []table) (r probeResult) {
	r.ops = map[string]bool{}
	bad := func(f string, a ...any) { r.fails = append(r.fails, t.full()+": "+fmt.Sprintf(f, a...)) }
	var routing []table
	if t.Parted && seedPlans[t.full()].sql == "" { // a definer call writes at now(): nothing is routed by key
		routing = kids
	}
	ins, err := statements(ctx, e, t, routing)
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
	for i, s := range ins {
		r.tried++
		if err := seedStmt(ctx, e, s, wsA); err != nil {
			switch {
			case i == 0 && t.Part && len(t.Policies) == 0 && state(err) == "42501":
				r.denied = true
				r.fails = append(r.fails, denyChecks(e, t, r.ops)...)
				return r
			case s.strict || !tolerated(err):
				bad("cannot seed statement %d (%s): a suite defect unless the app role deliberately has no write privilege (then list it in seedPlans), fix the seed", i, state(err))
			}
			continue
		}
		okA++
		if !s.fixed && !s.owner {
			seeded = append(seeded, s.sql)
		}
		if err := seedStmt(ctx, e, s, wsB); err == nil {
			okB++
			r.ok++
			r.countPath(s)
		} else if s.strict || !tolerated(err) {
			bad("tenant B cannot insert its own row of statement %d (%s) although tenant A could", i, state(err))
		}
	}
	r.routed = len(routing)
	noContext(e, t, ins[0], bad)
	attacks(e, t, seeded, a0+okA, b0+okB, bad, func(op string) { r.ops[op] = true })
	r.checkRouted(e, t, routing, bad)
	return r
}

func (r *probeResult) countPath(s stmt) {
	switch {
	case s.owner:
		r.byOwner++
	case s.fixed:
		r.byDefiner++
	default:
		r.byApp++
	}
}

// checkRouted: every child that received the routed rows of both tenants holds them (proved as the owner), and, being policy-less,
// still denies a direct access.
func (r *probeResult) checkRouted(e env, t table, routing []table, bad func(string, ...any)) {
	for _, k := range routing {
		for _, ws := range []string{wsA, wsB} {
			if err := placedAs(e, t, k, ws); err != nil {
				bad("row of %s routed into %s is not placed there (%s)", ws[:2], k.full(), err)
			}
		}
		r.placed++
		if len(k.Policies) == 0 {
			r.kidsDirect++
			if !k.Sel {
				r.kidsNoSelect++
			}
			r.fails = append(r.fails, denyChecks(e, k, map[string]bool{})...)
		}
	}
}
