package partitions

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const markDroppedSQL = `UPDATE partition_registry SET state = 'dropped', dropped_at = $2 WHERE partition_name = $1 AND state = 'attached'`

// dropOne drops one partition in its own transaction under the table's advisory lock: the registry row and the catalog bounds are checked again, the hold is
// evaluated, then DROP TABLE and the registry update commit together. A lock timeout or a refusal leaves the partition and the next run tries again.
func dropOne(d *Dropper, ctx context.Context, c candidate, res *Result) error {
	ctx, cancel := context.WithTimeout(ctx, d.step())
	defer cancel()
	hold := d.Hold
	if hold == nil {
		hold = NoHoldSource
	}
	var refused string
	var gone bool
	err := d.inTx(ctx, func(tx pgx.Tx) error {
		if err := exec(ctx, tx, "SET lock_timeout = "+lockMS(d.LockTimeout)); err != nil {
			return err
		}
		if err := exec(ctx, tx, lockSQL, c.t.Parent); err != nil {
			return err
		}
		now, err := d.dbNow(ctx, tx)
		if err != nil {
			return err
		}
		found, err := exists(ctx, tx, c.t, Span{c.name, c.from, c.to})
		if err != nil {
			return err
		}
		if !found {
			// gone already (another run, or by hand): the registry follows, and that is a success, not a drop of ours
			gone = true
			_, err = execRows(ctx, tx, markDroppedSQL, c.name, now)
			return err
		}
		if err := hold(ctx, tx, c.name); err != nil {
			refused = "hold"
			return d.refuse(ctx, tx, now, c.t.Parent, refused, res)
		}
		if err := exec(ctx, tx, "DROP TABLE "+pgx.Identifier{"public", c.name}.Sanitize()); err != nil {
			return err
		}
		n, err := execRows(ctx, tx, markDroppedSQL, c.name, now)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("registry row of %s not marked dropped (%d rows)", c.name, n)
		}
		return exec(ctx, tx, "RESET lock_timeout")
	})
	if err != nil {
		return fmt.Errorf("partitions: drop %s: %w", c.name, err)
	}
	if refused == "" && !gone {
		res.Dropped = append(res.Dropped, c.name)
	}
	return nil
}

func lockMS(d time.Duration) string {
	if d <= 0 {
		d = defaultLockTimeout
	}
	return lockMillis(d)
}

func init() { dropOneFn = dropOne }
