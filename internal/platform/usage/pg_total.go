package usage

import (
	"context"
	"errors"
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
