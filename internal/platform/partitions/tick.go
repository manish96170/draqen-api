package partitions

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// GateTick is the body of the scheduler's tick-partitions: it runs Report on the system pool and raises the alert for every blocked table. It reads only
// partition_gate and partition_registry, and writes nothing. Creating partitions is not part of this tick (it needs the owner connection, see Creator).
func GateTick(d db.DB, alert Alert) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		return d.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			_, err := Report(ctx, tx, alert)
			return err
		})
	}
}
