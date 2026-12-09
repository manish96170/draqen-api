package gate

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const raiseSQL = `SELECT ops.raise_partition_default_used($1)`

// OutboxAlert is the Alert of the tick: for a blocked table it calls ops.raise_partition_default_used, which writes the instance event
// system.partition_default_used into the outbox (action alarm_only), at most once per table and UTC day, from the gate row. It runs in a system transaction
// of its own. A refused write is returned: the tick fails and the condition stays visible. The clock argument is kept for the tick wiring; the day is the
// database's.
func OutboxAlert(d db.DB, _ clock.Clock) Alert {
	return func(ctx context.Context, s State) error {
		return d.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error {
			return eachRow(ctx, tx, raiseSQL, []any{s.Parent}, func(r pgx.Rows) error {
				var wrote bool
				return r.Scan(&wrote)
			})
		})
	}
}
