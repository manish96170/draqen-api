package partitions

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// DefaultMaxSkew is the host clock versus database clock difference above which the drop job refuses to drop.
const DefaultMaxSkew = 5 * time.Minute

// ErrClockSkew: the host clock and the database clock differ by more than MaxSkew. Nothing is dropped; a person checks the clocks.
var ErrClockSkew = &Coded{Code: "partition_clock_skew"}

// dbNow is the database time of the transaction q (transaction_timestamp()), the one authoritative time of the job.
func (d *Dropper) dbNow(ctx context.Context, q sender) (time.Time, error) {
	if d.TestNow != nil {
		return d.TestNow().UTC(), nil
	}
	var at time.Time
	err := scanRow(ctx, q, nowSQL, nil, &at)
	return at.UTC(), err
}

// checkSkew compares the host clock with the database clock; beyond MaxSkew it records a refusal and returns ErrClockSkew.
func (d *Dropper) checkSkew(ctx context.Context, res *Result) error {
	max := d.MaxSkew
	if max < 0 {
		return nil
	}
	if max == 0 {
		max = DefaultMaxSkew
	}
	var skew error
	err := d.inTx(ctx, func(tx pgx.Tx) error {
		db, err := d.dbNow(ctx, tx)
		if err != nil {
			return err
		}
		diff := d.Clock.Now().UTC().Sub(db)
		if diff < 0 {
			diff = -diff
		}
		if diff <= max {
			return nil
		}
		skew = &Coded{Code: ErrClockSkew.Code, Msg: fmt.Sprintf("host clock and database clock differ by %s (max %s)", diff.Round(time.Second), max)}
		return d.refuse(ctx, tx, db, "environment", "clock_skew", res)
	})
	if err != nil {
		return err
	}
	return skew
}
