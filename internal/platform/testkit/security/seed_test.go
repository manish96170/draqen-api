//go:build dbtest

package security

import "context"

// probeResult says how a table was covered: failures, whether it was default-denied (a policy-less partition), and the seeds and
// operations really exercised, so the report counts what ran and never what was merely attempted.
type probeResult struct {
	fails                             []string
	denied                            bool
	tried, ok                         int
	routed                            int
	ops                               map[string]bool
	kidsDirect                        int // policy-less child partitions checked directly while holding rows routed through this parent
	kidsNoSelect                      int
	byApp, byDefiner, byOwner, placed int
	naShapes                          int // row layouts that do not apply to the table (see plan.oneRow), neither seeded nor counted as tested
}

// stmt is one seed. owner: run through the declared owner step (a table the app role deliberately cannot write); fixed: a definer call
// of seedPlans, not a generated INSERT, so it has no $1 and cannot be replayed as a foreign insert.
type stmt struct {
	sql          string
	owner, fixed bool
}

// deniedErr: the expected refusals of a missing or malformed tenant context (RLS violation, or the GUC is not a uuid).
func deniedErr(err error) bool { s := state(err); return s == "42501" || s == "22P02" }

// statements are the inserts of one table: every row layout, plus for a partitioned parent one row per direct child routed through the
// parent. Every statement must seed: a refusal is a failure of the suite, never a tolerated skip. The one exception is a table that holds a
// single row per workspace (plan.oneRow): only its one valid layout exists, and the others are counted as not applicable, never seeded.
func statements(ctx context.Context, e env, t table, kids []table) (out []stmt, na int, err error) {
	plan := seedPlans[t.full()]
	if err := seedPrerequisites(ctx, e, t.full()); err != nil {
		return nil, 0, err
	}
	if plan.sql != "" {
		return []stmt{{sql: plan.sql, fixed: true, owner: plan.owner}}, 0, nil
	}
	cols, err := columnsOf(ctx, e, t)
	if err != nil {
		return nil, 0, err
	}
	seen := map[string]bool{}
	add := func(ts string, sh shape) error {
		q, err := insertSQL(cols, t, ts, sh)
		if err == nil && !seen[q] {
			seen[q], out = true, append(out, stmt{sql: q, owner: plan.owner})
		}
		return err
	}
	shs := shapesOf(cols)
	if t.Part || plan.oneRow || oneRowTables[t.full()] {
		shs, na = shs[:1], len(shs)-1
		if t.Part {
			na = 0
		}
	}
	for _, sh := range shs {
		if err := add(t.tsFor(), sh); err != nil {
			return nil, 0, err
		}
	}
	for _, k := range kids {
		if err := add(k.tsFor(), shape{}); err != nil {
			return nil, 0, err
		}
	}
	return out, na, nil
}
