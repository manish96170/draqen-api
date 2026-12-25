package partitions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const markDroppedSQL = `UPDATE partition_registry SET state = 'dropped', dropped_at = $2 WHERE partition_name = $1 AND state = 'attached'`

// dropOne drops one partition in its own transaction under the table's advisory lock: the registry row and the catalog bounds are checked again, the hold is
// evaluated, then DROP TABLE and the registry update commit together. A lock timeout or a refusal leaves the partition and the next run tries again.
func (d *Dropper) dropOne(ctx context.Context, c candidate, now time.Time, res *Result) error {
	ctx, cancel := context.WithTimeout(ctx, d.step())
	defer cancel()
	hold := d.Hold
	if hold == nil {
		hold = NoHoldSource
	}
	var refused string
	err := d.inTx(ctx, func(tx pgx.Tx) error {
		if err := exec(ctx, tx, "SET lock_timeout = "+d.lockMS()); err != nil {
			return err
		}
		if err := exec(ctx, tx, lockSQL, c.t.Parent); err != nil {
			return err
		}
		found, err := exists(ctx, tx, c.t, Span{c.name, c.from, c.to})
		if err != nil || !found {
			return errors.Join(err, errIfMissing(found, c.name))
		}
		if err := hold(ctx, tx, c.name); err != nil {
			refused = "hold"
			return d.refuse(ctx, tx, now, c.t.Parent, refused, res)
		}
		if err := exec(ctx, tx, "DROP TABLE "+pgx.Identifier{"public", c.name}.Sanitize()); err != nil {
			return err
		}
		if err := exec(ctx, tx, markDroppedSQL, c.name, now); err != nil {
			return err
		}
		return exec(ctx, tx, "RESET lock_timeout")
	})
	if err != nil {
		return fmt.Errorf("partitions: drop %s: %w", c.name, err)
	}
	if refused == "" {
		res.Dropped = append(res.Dropped, c.name)
	}
	return nil
}

func errIfMissing(found bool, name string) error {
	if found {
		return nil
	}
	return &Coded{Code: ErrBoundsMismatch.Code, Msg: name + " is registered but the relation does not exist; a person must reconcile the registry"}
}
