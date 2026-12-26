package migrate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// The partition step (F00-U67): creating a partition needs the table owner, so it runs here, on the owner connection of every migrate run, after the files are
// applied. A deploy therefore always extends coverage to the horizon (30 days for daily tables, 3 months for monthly) before the app starts, and a failure
// fails the run (fail closed), because a table that is not extended ends in its DEFAULT partition and the write gate.

// DefaultPartitionBudget bounds the whole partition step.
const DefaultPartitionBudget = 2 * time.Minute

// ErrPartitions is the code of a failed partition step (errors.Is matches a PartitionError).
var ErrPartitions = errors.New("partition_step_failed")

// PartitionError wraps the failure of the partition step; Err carries the coded errors of the creator (partition_lock_timeout, partition_bounds_mismatch).
type PartitionError struct{ Err error }

func (e *PartitionError) Error() string {
	return "migrate: " + ErrPartitions.Error() + ": partition coverage was not extended: " + e.Err.Error()
}
func (e *PartitionError) Unwrap() error        { return e.Err }
func (e *PartitionError) Is(target error) bool { return target == ErrPartitions }

// partitioner is implemented by the PostgreSQL store (the one with an owner connection); a store without it has no partitions to create.
type partitioner interface {
	Partitions(ctx context.Context, clk clock.Clock, budget time.Duration) (partitions.Result, error)
}

// PartitionParams is one `migrate partitions` run: only the partition step, on the owner connection.
type PartitionParams struct {
	DSN    string
	Clock  clock.Clock   // nil means the system clock
	Budget time.Duration // zero means DefaultPartitionBudget
	// AutoDrop is the raw operator setting DRAQEN_PARTITION_AUTODROP (partitions.EnvAutoDrop): empty or "on" drops expired partitions after the alert window, "off"
	// only creates, anything else fails the run closed. Only this step drops; migrate.Up never does.
	AutoDrop string
	open     func(ctx context.Context, dsn string) (store, func(), error)
}

// Partitions runs the partition step alone: what a scheduled owner job calls between deploys. It is idempotent and safe next to a running migrate.
func Partitions(ctx context.Context, p PartitionParams) (partitions.Result, error) {
	if p.DSN == "" {
		return partitions.Result{}, ErrNoDSN
	}
	open := p.open
	if open == nil {
		open = openPg
	}
	st, closeFn, err := open(ctx, p.DSN)
	if err != nil {
		return partitions.Result{}, err
	}
	defer closeFn()
	res, err := coverPartitions(ctx, st, p.Clock, p.Budget)
	if err != nil {
		return res, err
	}
	dr, ok := st.(dropper)
	if !ok {
		return res, nil
	}
	clk := p.Clock
	if clk == nil {
		clk = clock.System()
	}
	dres, err := dr.Drops(ctx, clk, p.AutoDrop, p.Budget)
	res.Dropped, res.Pending, res.Refused, res.Notices = dres.Dropped, dres.Pending, dres.Refused, dres.Notices
	if err != nil {
		return res, &PartitionError{Err: err}
	}
	return res, nil
}

// dropper is implemented by the PostgreSQL store (owner connection).
type dropper interface {
	Drops(ctx context.Context, clk clock.Clock, setting string, budget time.Duration) (partitions.Result, error)
}

// Drops runs the drop job on this (owner) connection; it does nothing before partition_job_log exists.
func (s *PgStore) Drops(ctx context.Context, clk clock.Clock, setting string, budget time.Duration) (partitions.Result, error) {
	var have bool
	if err := s.c.QueryRow(ctx, `SELECT to_regclass('public.partition_job_log') IS NOT NULL`).Scan(&have); err != nil {
		return partitions.Result{}, err
	}
	if !have {
		return partitions.Result{Notices: []string{"partition_job_log does not exist: the drop job did not run (apply the migration 20261225020100)"}}, nil
	}
	d := &partitions.Dropper{Clock: clk, DB: connBeginner{s.c}, Setting: setting, Budget: budget}
	if f, ok := clk.(*clock.FakeClock); ok {
		// test-only: a FakeClock only exists in tests (nothing in production builds one), and it then stands for the database time as well
		d.TestNow = f.Now
	}
	return d.Run(ctx)
}

func coverPartitions(ctx context.Context, st store, clk clock.Clock, budget time.Duration) (partitions.Result, error) {
	pt, ok := st.(partitioner)
	if !ok {
		return partitions.Result{}, nil
	}
	if clk == nil {
		clk = clock.System()
	}
	if budget <= 0 {
		budget = DefaultPartitionBudget
	}
	res, err := pt.Partitions(ctx, clk, budget)
	if err != nil {
		return res, &PartitionError{Err: err}
	}
	return res, nil
}

// connBeginner adapts the one migrate connection to the creator: every attempt is its own transaction on it.
type connBeginner struct{ c conn }

func (b connBeginner) Begin(ctx context.Context) (pgx.Tx, error) {
	return b.c.BeginTx(ctx, pgx.TxOptions{})
}

// Partitions runs the creator over every registered table on this (owner) connection. It does nothing before partition_registry exists, so a first run on
// an empty database, or one whose files do not carry the registry, is not an error.
func (s *PgStore) Partitions(ctx context.Context, clk clock.Clock, budget time.Duration) (partitions.Result, error) {
	var have bool
	if err := s.c.QueryRow(ctx, `SELECT to_regclass('public.partition_registry') IS NOT NULL`).Scan(&have); err != nil || !have {
		return partitions.Result{}, err
	}
	return (&partitions.Creator{Clock: clk, DB: connBeginner{s.c}, Budget: budget}).Run(ctx)
}

func printPartitions(out io.Writer, res partitions.Result) {
	for _, n := range res.Created {
		_, _ = fmt.Fprintf(out, "partitions created %s\n", n)
	}
	_, _ = fmt.Fprintf(out, "partitions existing %d\n", res.Existing)
	for _, n := range res.Dropped {
		_, _ = fmt.Fprintf(out, "partitions dropped %s\n", n)
	}
	_, _ = fmt.Fprintf(out, "partitions pending-drop %d refused %d\n", len(res.Pending), len(res.Refused))
	for _, n := range res.Notices {
		_, _ = fmt.Fprintf(out, "partitions notice %s\n", n)
	}
}
