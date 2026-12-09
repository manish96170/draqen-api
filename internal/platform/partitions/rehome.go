package partitions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

// MaxRehomeSpans bounds the partitions one re-homing may create: rows spread over more days or months than this are a sign of something else, and a person decides.
const MaxRehomeSpans = 400

// ErrRehomeTooWide: the rows of a DEFAULT partition need more than MaxRehomeSpans new partitions. Nothing was moved.
// ErrUnknownTable: the table is not in partition_registry or has no DEFAULT partition.
var (
	ErrRehomeTooWide = &Coded{Code: "partition_rehome_too_wide"}
	ErrUnknownTable  = &Coded{Code: "partition_unknown_table"}
)

// RehomeResult reports one re-homing: the rows moved out of the DEFAULT partition, the partitions created for them and the ones that already existed.
type RehomeResult struct {
	Parent   string
	Moved    int64
	Created  []string
	Existing int
}

const (
	keySQL     = `SELECT pg_get_partkeydef(to_regclass($1::text))`
	columnsSQL = `SELECT string_agg(quote_ident(attname), ', ' ORDER BY attnum) FROM pg_attribute WHERE attrelid = to_regclass($1::text) AND attnum > 0 AND NOT attisdropped AND attgenerated = ''`
	gateSQL    = `SELECT default_rows FROM partition_gate WHERE parent_table = $1`
)

var keyRe = regexp.MustCompile(`^RANGE \(([a-z][a-z0-9_]*)\)$`)

// Rehome moves every row of the DEFAULT partition of parent into the partitions of its range, creating the missing ones, in one transaction on the owner
// connection: either every row is moved (and the write gate clears) or nothing changes.
//
// Nothing can read a DEFAULT partition across tenants (FORCE RLS, no policy), so the owner lifts FORCE on the DEFAULT partition and on the target partitions
// inside the transaction and restores it before the commit; no other session sees the state in between. Concurrency: the transaction takes the table's advisory
// lock (the creator waits for it), and CREATE TABLE ... PARTITION OF takes ACCESS EXCLUSIVE on the parent until the commit, so writers to the table queue behind
// the move (they are not refused and lose nothing; they route again after the commit, into the new partitions). Readers of the parent queue the same way.
// The DEFAULT partition is emptied with TRUNCATE once its rows are copied to a temporary table (the trigger of TRUNCATE resets the gate count, which also clears a stale count left by the migration's guess).
// A lock timeout is retried like the creator's.
func (c *Creator) Rehome(ctx context.Context, parent string) (RehomeResult, error) {
	if c.DB == nil || c.Clock == nil {
		return RehomeResult{}, errors.New("partitions: Creator needs a database and a clock")
	}
	budget := c.Budget
	if budget <= 0 {
		budget = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	for attempt := 1; ; attempt++ {
		res, err := c.rehomeOnce(ctx, parent)
		if !isLockTimeout(err) {
			return res, err
		}
		if attempt >= c.attempts() {
			return RehomeResult{}, &Coded{Code: ErrLockTimeout.Code, Msg: fmt.Sprintf("no lock on %s in %v after %d attempts", parent, c.lockTimeout(), attempt), Cause: err}
		}
		if perr := c.pause(ctx, attempt); perr != nil {
			return RehomeResult{}, perr
		}
	}
}

func (c *Creator) rehomeOnce(ctx context.Context, parent string) (RehomeResult, error) {
	res := RehomeResult{Parent: parent}
	tx, err := c.DB.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err = exec(ctx, tx, "SET lock_timeout = "+lockMillis(c.lockTimeout())); err != nil {
		return res, err
	}
	if err = exec(ctx, tx, lockSQL, parent); err != nil {
		return res, err
	}
	t, err := tableOf(ctx, tx, parent)
	if err != nil {
		return res, err
	}
	// The parent first: a statement that holds it and waits for the DEFAULT partition would deadlock with the CREATE below, so in-flight writers finish and new ones queue.
	if err = exec(ctx, tx, "LOCK TABLE "+pgx.Identifier{"public", parent}.Sanitize()+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return res, err
	}
	if err = c.moveRows(ctx, tx, t, &res); err != nil {
		return res, err
	}
	if err = exec(ctx, tx, "RESET lock_timeout"); err != nil {
		return res, err
	}
	return res, tx.Commit(ctx)
}

func tableOf(ctx context.Context, tx pgx.Tx, parent string) (Table, error) {
	tables, err := Load(ctx, tx)
	if err != nil {
		return Table{}, err
	}
	for _, t := range tables {
		if t.Parent != parent {
			continue
		}
		var ok bool
		if err = scanRow(ctx, tx, hasDefaultSQL, []any{"public." + parent, "public." + parent + "_default"}, &ok); err != nil || !ok {
			return Table{}, errors.Join(err, &Coded{Code: ErrUnknownTable.Code, Msg: parent + " has no DEFAULT partition"})
		}
		return t, nil
	}
	return Table{}, &Coded{Code: ErrUnknownTable.Code, Msg: parent + " is not in partition_registry"}
}

func (c *Creator) moveRows(ctx context.Context, tx pgx.Tx, t Table, res *RehomeResult) error {
	var def, key, cols string
	def = pgx.Identifier{"public", t.Parent + "_default"}.Sanitize()
	if err := scanRow(ctx, tx, keySQL, []any{"public." + t.Parent}, &key); err != nil {
		return err
	}
	m := keyRe.FindStringSubmatch(key)
	if m == nil {
		return fmt.Errorf("partitions: %s: partition key %q is not one plain column", t.Parent, key)
	}
	key = pgx.Identifier{m[1]}.Sanitize()
	if err := scanRow(ctx, tx, columnsSQL, []any{"public." + t.Parent + "_default"}, &cols); err != nil {
		return err
	}
	if err := exec(ctx, tx, "ALTER TABLE "+def+" NO FORCE ROW LEVEL SECURITY"); err != nil {
		return err
	}
	var n int64
	if err := scanRow(ctx, tx, "SELECT count(*) FROM "+def, nil, &n); err != nil {
		return err
	}
	if n > 0 {
		if err := exec(ctx, tx, "CREATE TEMP TABLE rehome_rows ON COMMIT DROP AS SELECT "+cols+" FROM "+def); err != nil {
			return err
		}
	}
	// Emptied first: CREATE TABLE ... PARTITION OF refuses a range the DEFAULT partition still holds rows for.
	if err := exec(ctx, tx, "TRUNCATE "+def); err != nil {
		return err
	}
	if n > 0 {
		if err := c.place(ctx, tx, t, key, cols, n, res); err != nil {
			return err
		}
	}
	if err := exec(ctx, tx, "ALTER TABLE "+def+" FORCE ROW LEVEL SECURITY"); err != nil {
		return err
	}
	var left int64
	if err := scanRow(ctx, tx, gateSQL, []any{t.Parent}, &left); err != nil || left != 0 {
		return errors.Join(err, fmt.Errorf("partitions: %s: the gate count is %d after the move, expected 0", t.Parent, left))
	}
	return nil
}
