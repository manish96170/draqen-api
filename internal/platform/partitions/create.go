package partitions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// beginner opens a transaction on the OWNER connection (draqen_migrate or draqen_owner): only the table owner may create a partition.
type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Creator creates the missing partitions. Run is idempotent and safe to run concurrently: one advisory lock per table serialises the creators, and the existence
// of a partition is checked again under it. It creates nothing but partitions, and never drops or detaches.
type Creator struct {
	Clock  clock.Clock
	DB     beginner
	Budget time.Duration // the whole run; zero means two minutes
	// BoundedOnly skips the tables that have only their DEFAULT partition (the rule H bootstrap); the test template uses it.
	BoundedOnly bool
	Step        time.Duration // one attempt at one partition; zero means ten seconds
	// LockTimeout bounds every lock wait of the DDL transaction (zero: 2 s, at most 30 s); Attempts is how often a lock timeout is retried (zero: 3, at most 5).
	LockTimeout time.Duration
	Attempts    int
	Sleep       func(ctx context.Context, d time.Duration) error // back-off between attempts; nil waits on a timer
	Jitter      func() float64                                   // [0, 1); nil is clock.Jitter
}

// Run covers every registered table up to its horizon. Per-partition failures are joined and do not stop the other partitions.
func (c *Creator) Run(ctx context.Context) (Result, error) {
	if c.DB == nil || c.Clock == nil {
		return Result{}, errors.New("partitions: Creator needs a database and a clock")
	}
	budget := c.Budget
	if budget <= 0 {
		budget = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	now := c.Clock.Now()
	tables, err := c.tables(ctx)
	if err != nil {
		return Result{}, err
	}
	var res Result
	var errs []error
	for _, t := range tables {
		if ctx.Err() != nil {
			res.Truncated = true
			break
		}
		if err := c.cover(ctx, t, now, &res); err != nil {
			errs = append(errs, err)
		}
		n, err := c.healGrants(ctx, t)
		res.Regranted += n
		if err != nil {
			errs = append(errs, err)
		}
	}
	return res, errors.Join(errs...)
}

func (c *Creator) tables(ctx context.Context) ([]Table, error) {
	tx, err := c.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if c.BoundedOnly {
		return LoadBounded(ctx, tx)
	}
	return Load(ctx, tx)
}

// cover creates every missing span of the table in one transaction, so a table is covered completely or not at all: a row of the DEFAULT partition in any span
// fails the whole transaction and nothing is created, moved or registered.
func (c *Creator) cover(ctx context.Context, t Table, now time.Time, res *Result) error {
	if ctx.Err() != nil {
		res.Truncated = true
		return nil
	}
	spans := t.Spans(now)
	made, err := c.one(ctx, t, spans)
	if err != nil {
		if errors.Is(err, ErrLockTimeout) || errors.Is(err, ErrDefaultHasRows) {
			return err
		}
		return fmt.Errorf("partitions: %s: %w", t.Parent, err)
	}
	res.Created = append(res.Created, made...)
	res.Existing += len(spans) - len(made)
	return nil
}

const (
	lockSQL = `SELECT pg_advisory_xact_lock(hashtextextended('partitions:' || $1::text, 0))`
	// hasDefaultSQL: the DEFAULT partition of the table; without one a row outside every partition has nowhere to go and the gate cannot see it.
	hasDefaultSQL = `SELECT EXISTS (SELECT 1 FROM pg_inherits i WHERE i.inhparent = to_regclass($1::text) AND i.inhrelid = to_regclass($2::text))`
	registerSQL   = `INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (partition_name) DO NOTHING`
)

// once is one attempt in its own transaction under the lock timeout, the table's advisory lock held for its length; it creates every span that is missing.
func (c *Creator) once(ctx context.Context, t Table, spans []Span) (made []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.step())
	defer cancel()
	tx, err := c.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err = exec(ctx, tx, "SET lock_timeout = "+lockMillis(c.lockTimeout())); err != nil {
		return nil, err
	}
	if err = exec(ctx, tx, lockSQL, t.Parent); err != nil {
		return nil, err
	}
	var hasDefault bool
	if err = scanRow(ctx, tx, hasDefaultSQL, []any{"public." + t.Parent, "public." + t.Parent + "_default"}, &hasDefault); err != nil {
		return nil, err
	}
	for _, sp := range spans {
		found, err := exists(ctx, tx, t, sp)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", sp.Name, err)
		}
		if found {
			continue
		}
		if !hasDefault {
			return nil, fmt.Errorf("%s has no DEFAULT partition (migrations create it)", t.Parent)
		}
		if err = createPartition(ctx, tx, t, sp); err != nil {
			return nil, defaultRowsError(t, sp, err)
		}
		made = append(made, sp.Name)
	}
	if err = exec(ctx, tx, "RESET lock_timeout"); err != nil {
		return nil, err
	}
	return made, tx.Commit(ctx)
}

// defaultRowsError turns the check violation Postgres raises when the DEFAULT partition holds rows of the new range (23514, "updated partition constraint for
// default partition ... would be violated by some row") into ErrDefaultHasRows; any other error is returned as it is.
func defaultRowsError(t Table, sp Span, err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23514" && strings.Contains(pe.Message, "default partition") {
		return &Coded{Code: ErrDefaultHasRows.Code, Msg: t.Parent + "_default holds rows in " + sp.Name + " range; run `dq migrate rehome " + t.Parent + "`", Cause: err}
	}
	return err
}
