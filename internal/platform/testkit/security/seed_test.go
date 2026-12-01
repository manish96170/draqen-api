//go:build dbtest

package security

import (
	"context"
	"fmt"
)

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
	skips                             []string // every seed shape refused by a constraint, as skipKey
}

// stmt is one seed. owner: run through the declared owner step (a table the app role deliberately cannot write); fixed: a definer call
// of seedPlans, not a generated INSERT, so it has no $1 and cannot be replayed as a foreign insert.
type stmt struct {
	sql           string
	strict, owner bool
	fixed         bool
	shape         string // the row layout (kind and column) of a generated INSERT
}

// deniedErr: the expected refusals of a missing or malformed tenant context (RLS violation, or the GUC is not a uuid).
func deniedErr(err error) bool { s := state(err); return s == "42501" || s == "22P02" }

// statements are the inserts of one table: every shape, plus for a partitioned parent one row per direct child routed through the
// parent. The first of the shapes and every routed row must seed; the other shapes may be refused by a check or unique constraint.
func statements(ctx context.Context, e env, t table, kids []table) ([]stmt, error) {
	plan := seedPlans[t.full()]
	if plan.sql != "" {
		return []stmt{{sql: plan.sql, strict: true, fixed: true}}, nil
	}
	cols, err := columnsOf(ctx, e, t)
	if err != nil {
		return nil, err
	}
	var out []stmt
	seen := map[string]bool{}
	add := func(ts string, sh shape, strict bool) error {
		q, err := insertSQL(cols, t, ts, sh)
		if err == nil && !seen[q] {
			seen[q], out = true, append(out, stmt{sql: q, strict: strict, owner: plan.owner, shape: fmt.Sprintf("k%d:%s", sh.kind, sh.col)})
		}
		return err
	}
	shs := shapesOf(cols)
	if t.Part {
		shs = shs[:1]
	}
	for i, sh := range shs {
		if err := add(t.tsFor(), sh, i == 0); err != nil {
			return nil, err
		}
	}
	for _, k := range kids {
		if err := add(k.tsFor(), shape{}, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}
