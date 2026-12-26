package partitions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// dropBeginner opens a transaction on the OWNER connection (same as the creator's).
type dropBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// dropOneFn is set by drop_one.go (the one file that runs DROP TABLE, exempt from neonlint).
var dropOneFn func(d *Dropper, ctx context.Context, c candidate, res *Result) error

// Dropper drops expired partitions, on the same owner connection as the Creator (DROP needs the table owner; no new privilege, grant or definer function).
// A partition is dropped only when range_to <= now - declared retention (RetentionDays), never the DEFAULT partition, never when its table has no declared
// retention (class L, unknown class S table), never when a legal hold cannot be ruled out (Hold), and never before AlertWindow has passed since the first
// notice of this environment (the first time any partition became droppable). Setting is the raw operator setting (EnvAutoDrop).
//
// Every decision of the deletion (the window, the retention boundary, the logged times) uses the DATABASE time read in the transaction that reads or writes
// partition_job_log (transaction_timestamp()), never the host clock: a host clock that jumps forward cannot shorten the window or the retention. The host Clock is
// only compared with the database time (ErrClockSkew when they differ by more than MaxSkew, nothing is dropped).
type Dropper struct {
	Clock       clock.Clock // host clock: only for the skew guard
	DB          dropBeginner
	Setting     string
	Hold        HoldChecker // nil means NoHoldSource: nothing is dropped until a real hold source exists
	Budget      time.Duration
	Step        time.Duration
	LockTimeout time.Duration

	// MaxSkew is the largest accepted difference between the host clock and the database clock; 0 means DefaultMaxSkew, negative turns the guard off (tests only).
	MaxSkew time.Duration
	// TestNow replaces the database time. It is a Go field for tests only: the migrate runner never sets it and no setting or environment variable can.
	TestNow func() time.Time
}

func (d *Dropper) step() time.Duration {
	if d.Step <= 0 {
		return 10 * time.Second
	}
	return d.Step
}

// inTx runs fn in its own transaction on the owner connection.
func (d *Dropper) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := d.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Run records a flip of the setting, then (setting on) finds the droppable partitions and drops them when the alert window has passed. An invalid setting is an
// error and drops nothing; off drops nothing and is not an error.
func (d *Dropper) Run(ctx context.Context) (Result, error) {
	if d.DB == nil || d.Clock == nil {
		return Result{}, errors.New("partitions: Dropper needs a database and a clock")
	}
	budget := d.Budget
	if budget <= 0 {
		budget = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	on, perr := ParseAutoDrop(d.Setting)
	var res Result
	if err := d.recordFlip(ctx, on, perr, &res); err != nil {
		return res, err
	}
	if perr != nil || !on {
		return res, perr
	}
	if err := d.checkSkew(ctx, &res); err != nil {
		return res, err
	}
	return d.drop(ctx, res)
}

type candidate struct {
	t        Table
	name     string
	from, to time.Time
}

func (d *Dropper) drop(ctx context.Context, res Result) (Result, error) {
	var errs []error
	var due []candidate
	err := d.inTx(ctx, func(tx pgx.Tx) error {
		now, err := d.dbNow(ctx, tx)
		if err != nil {
			return err
		}
		tables, err := Load(ctx, tx)
		if err != nil {
			return err
		}
		for _, t := range tables {
			c, err := d.expired(ctx, tx, t, now, &res)
			errs = append(errs, err)
			due = append(due, c...)
		}
		return nil
	})
	if err != nil || len(due) == 0 {
		return res, errors.Join(append(errs, err)...)
	}
	open, err := d.windowOpen(ctx, due, &res)
	if err != nil || !open {
		return res, errors.Join(append(errs, err)...)
	}
	for _, c := range due {
		errs = append(errs, dropOneFn(d, ctx, c, &res))
	}
	return res, errors.Join(errs...)
}

const candidatesSQL = `SELECT partition_name, range_from, range_to FROM partition_registry
  WHERE parent_table = $1 AND state = 'attached' AND range_from > '-infinity' AND range_to < 'infinity' ORDER BY range_to`

// expired lists the attached bounded partitions of t whose retention has passed. A table without declared retention is refused once (logged), not dropped.
func (d *Dropper) expired(ctx context.Context, tx pgx.Tx, t Table, now time.Time, res *Result) ([]candidate, error) {
	days, err := RetentionDays(t.Parent, t.Class)
	if err != nil {
		return nil, d.refuse(ctx, tx, now, t.Parent, "no_retention", res)
	}
	var out []candidate
	err = eachRow(ctx, tx, candidatesSQL, []any{t.Parent}, func(r pgx.Rows) error {
		c := candidate{t: t}
		if e := r.Scan(&c.name, &c.from, &c.to); e != nil {
			return e
		}
		c.from, c.to = c.from.UTC(), c.to.UTC()
		if Droppable(c.to, now, days) {
			out = append(out, c)
		}
		return nil
	})
	return out, err
}

// windowOpen is false (and records the first notice) until AlertWindow has passed since the first notice of the environment.
func (d *Dropper) windowOpen(ctx context.Context, due []candidate, res *Result) (bool, error) {
	var open bool
	err := d.inTx(ctx, func(tx pgx.Tx) error {
		if err := exec(ctx, tx, jobLockSQL); err != nil {
			return err
		}
		now, err := d.dbNow(ctx, tx)
		if err != nil {
			return err
		}
		first, err := firstNotice(ctx, tx)
		if err != nil {
			return err
		}
		if first == nil {
			res.Notices = append(res.Notices, fmt.Sprintf("first drop notice: %d partitions are droppable, no drop before %s", len(due), now.Add(AlertWindow).Format(time.RFC3339)))
			return writeLog(ctx, tx, now, "first_notice", "environment", map[string]any{"droppable": len(due), "first": due[0].name, "drop_not_before": now.Add(AlertWindow)})
		}
		open = !now.Before(first.UTC().Add(AlertWindow))
		return nil
	})
	if !open {
		for _, c := range due {
			res.Pending = append(res.Pending, c.name)
		}
	}
	return open, err
}
