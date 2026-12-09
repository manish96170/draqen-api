package gate

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// Alerts are the callbacks of the tick; a nil one is skipped (the error of the tick still reports the condition).
type Alerts struct {
	Default  Alert                    // a DEFAULT partition holds rows (system.partition_default_used), see OutboxAlert
	Coverage partitions.CoverageAlert // a daily table has fewer than MinCoverageDays of partitions ahead (nil: the tick error partition_low_coverage names the table and the days)
}

// GateTick is the body of the scheduler's tick-partitions: on the system pool it runs Report (the write gate) and ReportCoverage (days left) in a read-only
// transaction, then, after that transaction ended, raises the alerts (an alert may write, and must not hold the read connection while it does). Creating
// partitions is not part of this tick: it needs the owner connection and runs from the migrate entrypoint (migrate.Up, `dq migrate partitions`, the scheduled
// owner job).
func GateTick(d db.DB, clk clock.Clock, a Alerts) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		var blocked []State
		var low []partitions.Cover
		var errs []error
		err := d.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			blocked, low, errs = nil, nil, nil
			_, gerr := Report(ctx, tx, func(_ context.Context, s State) error { blocked = append(blocked, s); return nil })
			_, cerr := partitions.ReportCoverage(ctx, tx, clk, func(_ context.Context, c partitions.Cover) error { low = append(low, c); return nil })
			errs = append(errs, gerr, cerr)
			return nil
		})
		errs = append(errs, err)
		for _, s := range blocked {
			if a.Default != nil {
				errs = append(errs, a.Default(ctx, s))
			}
		}
		for _, c := range low {
			if a.Coverage != nil {
				errs = append(errs, a.Coverage(ctx, c))
			}
		}
		return errors.Join(errs...)
	}
}
