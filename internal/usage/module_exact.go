package usage

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// AddExact is the exact path of RULE-8 for rule_evaluations: the increment is written straight to the store in the caller's transaction (no
// buffer, no soft overshoot) and the thresholds are evaluated on the stored total in that same transaction, so a rollback removes both.
func (e *Engine) AddExact(ctx context.Context, tx pgx.Tx, ws uuid.UUID, dim string, n int64) error {
	const metric = "rule_evaluations"
	if !exactMetrics[metric] || ws == uuid.Nil || n <= 0 || !validDim(dim) {
		return ErrBadValue
	}
	period := monthStart(e.d.Clock.Now())
	r, ok := e.ruleFor(metric)
	var limit int64
	var limited bool
	if ok {
		var err error
		if limit, limited, err = e.limitFor(ctx, ws, r); err != nil {
			return err
		}
	}
	rows := []Row{{Workspace: ws, Metric: metric, Period: period, Value: n}}
	if limited {
		rows[0].Limit = &limit
	}
	if dim != "" { // the per-rule breakdown is a second row; the plan total (dimension "") is what the limit reads
		rows = append(rows, Row{Workspace: ws, Metric: metric, Period: period, Dimension: dim, Value: n})
	}
	stored, err := e.d.Store.ApplyTx(ctx, tx, rows)
	if err != nil {
		return err
	}
	e.reads.clear()
	if !limited {
		return nil
	}
	for _, st := range stored {
		if st.Dimension == "" {
			return e.th.evaluateTx(ctx, tx, ws, period, r, st.Value, limit)
		}
	}
	return nil
}
