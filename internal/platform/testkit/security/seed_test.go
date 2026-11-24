//go:build dbtest

package security

import "context"

// probeResult says how a table was covered: failures, whether it was default-denied (a policy-less partition), and the seeds and
// operations really exercised, so the report counts what ran and never what was merely attempted.
type probeResult struct {
	fails        []string
	denied       bool
	tried, ok    int
	routed       int
	ops          map[string]bool
	kidsDirect   int // policy-less child partitions checked directly while holding rows routed through this parent
	kidsNoSelect int
}

type stmt struct {
	sql    string
	strict bool
}

// deniedErr: the expected refusals of a missing or malformed tenant context (RLS violation, or the GUC is not a uuid).
func deniedErr(err error) bool { s := state(err); return s == "42501" || s == "22P02" }

// statements are the inserts of one table: every shape, plus for a partitioned parent one row per direct child routed through the
// parent. The first of the shapes and every routed row must seed; the other shapes may be refused by a check or unique constraint.
func statements(ctx context.Context, e env, t table, kids []table) ([]stmt, error) {
	cols, err := columnsOf(ctx, e, t)
	if err != nil {
		return nil, err
	}
	var out []stmt
	seen := map[string]bool{}
	add := func(ts string, sh shape, strict bool) error {
		q, err := insertSQL(cols, t, ts, sh)
		if err == nil && !seen[q] {
			seen[q], out = true, append(out, stmt{q, strict})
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
