package partitions

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// beginner opens a transaction on the OWNER connection (draqen_migrate or draqen_owner): only the table owner may create a partition.
type beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Span is one partition to exist: its name and the half-open range [From, To).
type Span struct {
	Name     string
	From, To time.Time
}

// Spans lists every partition from the one containing now up to and including the one containing the horizon.
func (t Table) Spans(now time.Time) []Span {
	var out []Span
	horizon := t.Horizon(now)
	for s := t.Start(now); !s.After(horizon); s = t.Next(s) {
		out = append(out, Span{t.Name(s), s, t.Next(s)})
	}
	return out
}

// Result reports one run. Truncated means the time budget ended before every table was covered; the next run continues.
type Result struct {
	Created   []string
	Existing  int
	Truncated bool
}

// Creator creates the missing partitions. Run is idempotent and safe to run concurrently: one advisory lock per table serialises the creators, and the existence
// of a partition is checked again under it. It creates nothing but partitions, and never drops or detaches.
type Creator struct {
	Clock  clock.Clock
	DB     beginner
	Budget time.Duration // the whole run; zero means two minutes
	Step   time.Duration // one partition, the lock wait included; zero means ten seconds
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
		if err := c.cover(ctx, t, now, &res); err != nil {
			errs = append(errs, err)
		}
		if ctx.Err() != nil {
			res.Truncated = true
			break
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
	return Load(ctx, tx)
}

func (c *Creator) cover(ctx context.Context, t Table, now time.Time, res *Result) error {
	var errs []error
	for _, sp := range t.Spans(now) {
		if ctx.Err() != nil {
			return errors.Join(errs...)
		}
		made, err := c.one(ctx, t, sp)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("partitions: %s: %w", sp.Name, err))
		case made:
			res.Created = append(res.Created, sp.Name)
		default:
			res.Existing++
		}
	}
	return errors.Join(errs...)
}

const (
	lockSQL   = `SELECT pg_advisory_xact_lock(hashtextextended('partitions:' || $1::text, 0))`
	existsSQL = `SELECT to_regclass($1::text) IS NOT NULL`
	// hasDefaultSQL: the DEFAULT partition of the table; without one a row outside every partition has nowhere to go and the gate cannot see it.
	hasDefaultSQL = `SELECT EXISTS (SELECT 1 FROM pg_inherits i WHERE i.inhparent = to_regclass($1::text) AND i.inhrelid = to_regclass($2::text))`
	registerSQL   = `INSERT INTO partition_registry (partition_name, parent_table, class, range_from, range_to) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (partition_name) DO NOTHING`
)

// one creates one partition in its own transaction; made is false when it already existed.
func (c *Creator) one(ctx context.Context, t Table, sp Span) (made bool, err error) {
	step := c.Step
	if step <= 0 {
		step = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, step)
	defer cancel()
	tx, err := c.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err = exec(ctx, tx, lockSQL, t.Parent); err != nil {
		return false, err
	}
	var exists, hasDefault bool
	if err = scanRow(ctx, tx, existsSQL, []any{"public." + sp.Name}, &exists); err != nil || exists {
		return false, err
	}
	if err = scanRow(ctx, tx, hasDefaultSQL, []any{"public." + t.Parent, "public." + t.Parent + "_default"}, &hasDefault); err != nil {
		return false, err
	}
	if !hasDefault {
		return false, fmt.Errorf("%s has no DEFAULT partition (migrations create it)", t.Parent)
	}
	child, parent := pgx.Identifier{"public", sp.Name}, pgx.Identifier{"public", t.Parent}
	f, u := sp.From.UTC(), sp.To.UTC() // always UTC midnights; the DDL takes literals, so the bounds are written from integers
	if err = exec(ctx, tx, "CREATE TABLE "+child.Sanitize()+" PARTITION OF "+parent.Sanitize()+" FOR VALUES FROM ('"+strconv.Itoa(f.Year())+"-"+strconv.Itoa(int(f.Month()))+"-"+strconv.Itoa(f.Day())+
		" 00:00:00+00') TO ('"+strconv.Itoa(u.Year())+"-"+strconv.Itoa(int(u.Month()))+"-"+strconv.Itoa(u.Day())+" 00:00:00+00')"); err != nil {
		return false, err
	}
	if err = exec(ctx, tx, "ALTER TABLE "+child.Sanitize()+" ENABLE ROW LEVEL SECURITY"); err != nil {
		return false, err
	}
	if err = exec(ctx, tx, "ALTER TABLE "+child.Sanitize()+" FORCE ROW LEVEL SECURITY"); err != nil {
		return false, err
	}
	if err = copyGrants(ctx, tx, "public."+t.Parent, sp.Name); err != nil {
		return false, err
	}
	if err = exec(ctx, tx, registerSQL, sp.Name, t.Parent, string(t.Class), sp.From, sp.To); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
