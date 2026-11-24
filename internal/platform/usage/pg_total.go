package usage

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Total reads one stored value; "*" sums every dimension (saturating). A missing row is 0, any error is returned, never turned into 0.
func (s *PgSink) Total(ctx context.Context, ws uuid.UUID, period time.Time, metric, dim string) (int64, error) {
	if ws == uuid.Nil {
		return 0, errors.New("usage: workspace required")
	}
	var v int64
	err := s.r.WithTx(ctx, db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		return scanSQL(ctx, tx, `SELECT least(coalesce(sum(value::numeric), 0), 9223372036854775807)::bigint FROM usage_counters
			WHERE workspace_id = $1 AND metric = $2 AND period_start = $3::date AND ($4 = '*' OR dimension = $4)`,
			[]any{ws, metric, period.UTC().Format("2006-01-02"), dim}, &v)
	})
	return v, err
}

// AddInTx adds n evaluations of metric rule_evaluations inside the caller's transaction (the one that runs the rule), so the count is
// exact: it commits and rolls back with the evaluation. The period is the UTC month of the database clock, whatever the session zone.
func AddInTx(ctx context.Context, tx db.Tx, ws uuid.UUID, n int64) error {
	if ws == uuid.Nil || n <= 0 {
		return errors.New("usage: AddInTx needs a workspace and a positive count")
	}
	return execSQL(ctx, tx, `INSERT INTO usage_counters (workspace_id, metric, period_start, dimension, kind, value)
		VALUES ($1, 'rule_evaluations', date_trunc('month', now() AT TIME ZONE 'UTC')::date, '', 'counter', $2)
		ON CONFLICT (workspace_id, metric, period_start, dimension) DO UPDATE SET last_flushed_at = now(), value = CASE
		  WHEN EXCLUDED.value > 9223372036854775807 - usage_counters.value THEN 9223372036854775807
		  ELSE usage_counters.value + EXCLUDED.value END`, ws, n)
}

// AddRulesInTx is the exact path of the events-rules consumer (06 13.7): it adds the evaluations of one batch per rule, and their sum as the
// workspace total (dimension ”), in the caller's transaction, the one that also records the consumer_inbox rows of that batch. Redelivery
// of the batch is then refused by the inbox and a rollback removes the counts with it. Rows are written in primary-key order (DEC-2). Counts
// must be positive and the rule ids non-nil; an invalid input changes nothing. The crossings of the plan (Buffered.PlanRules, read before
// the transaction) are evaluated and staged in the same transaction, so the count, usage_events row and event commit or roll back together.
func AddRulesInTx(ctx context.Context, tx db.Tx, ws uuid.UUID, perRule map[uuid.UUID]int64, plan RulePlan) error {
	if ws == uuid.Nil || len(perRule) == 0 {
		return errors.New("usage: AddRulesInTx needs a workspace and at least one rule count")
	}
	dims, vals := make([]string, 0, len(perRule)+1), make([]int64, 0, len(perRule)+1)
	var sum int64
	for id, n := range perRule {
		if id == uuid.Nil || n <= 0 {
			return errors.New("usage: AddRulesInTx needs non-nil rule ids and positive counts")
		}
		sum = satAdd(sum, n)
		dims = append(dims, "rule:"+id.String())
	}
	slices.Sort(dims)
	for _, d := range dims {
		id, _ := uuid.Parse(d[len("rule:"):])
		vals = append(vals, perRule[id])
	}
	dims, vals = append([]string{""}, dims...), append([]int64{sum}, vals...) // '' sorts before every other dimension
	var period time.Time
	err := scanSQL(ctx, tx, `WITH w AS (INSERT INTO usage_counters (workspace_id, metric, period_start, dimension, kind, value)
		SELECT $1, 'rule_evaluations', date_trunc('month', now() AT TIME ZONE 'UTC')::date, d, 'counter', v FROM unnest($2::text[], $3::bigint[]) AS t(d, v)
		ON CONFLICT (workspace_id, metric, period_start, dimension) DO UPDATE SET last_flushed_at = now(), value = CASE
		  WHEN EXCLUDED.value > 9223372036854775807 - usage_counters.value THEN 9223372036854775807
		  ELSE usage_counters.value + EXCLUDED.value END RETURNING period_start)
		SELECT period_start::timestamptz AT TIME ZONE 'UTC' FROM w LIMIT 1`, []any{ws, dims, vals}, &period)
	if err != nil {
		return err
	}
	specs := slices.Clone(plan.specs)
	for i := range specs {
		specs[i].ws, specs[i].period = ws, period.UTC()
	}
	return stageCrossings(ctx, tx, ws, specs)
}
