package usage

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// SetGauge overwrites one gauge in the caller's transaction (F25 8.3) and evaluates its thresholds in the same transaction, so a rollback
// removes the value and its crossing together. A gauge is never buffered: it is a snapshot, the latest value wins.
func (e *Engine) SetGauge(ctx context.Context, tx pgx.Tx, ws uuid.UUID, metric, dim string, v int64) error {
	kind, ok := metricKinds[metric]
	switch {
	case !ok:
		return ErrUnknownMetric
	case !kind:
		return ErrNotGauge
	case v < 0 || ws == uuid.Nil || !validDim(dim):
		return ErrBadValue
	}
	period := monthStart(e.d.Clock.Now())
	row := Row{Workspace: ws, Metric: metric, Period: period, Dimension: dim, Gauge: true, Value: v}
	r, hasRule := e.ruleFor(metric)
	var limit int64
	var limited bool
	if hasRule && dim == "" {
		var err error
		if limit, limited, err = e.limitFor(ctx, ws, r); err != nil {
			return err
		}
		if limited {
			row.Limit = &limit
		}
	}
	if _, err := e.d.Store.SetGauge(ctx, tx, row); err != nil {
		return err
	}
	e.reads.clear()
	if limited {
		return e.th.evaluateTx(ctx, tx, ws, period, r, v, limit)
	}
	return nil
}
