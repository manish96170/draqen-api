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
	Default  Alert                    // a DEFAULT partition holds rows (system.partition_default_used)
	Coverage partitions.CoverageAlert // a daily table has fewer than MinCoverageDays of partitions ahead
}

// GateTick is the body of the scheduler's tick-partitions: on the system pool it runs Report (the write gate) and ReportCoverage (days left) and raises the
// alerts. It reads only partition_gate and partition_registry, and writes nothing. Creating partitions is not part of this tick: it needs the owner connection
// and runs from the migrate entrypoint (migrate.Up, `dq migrate partitions`).
func GateTick(d db.DB, clk clock.Clock, a Alerts) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		return d.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			_, gerr := Report(ctx, tx, a.Default)
			_, cerr := partitions.ReportCoverage(ctx, tx, clk, a.Coverage)
			return errors.Join(gerr, cerr)
		})
	}
}
