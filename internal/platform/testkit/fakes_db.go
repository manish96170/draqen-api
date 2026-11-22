package testkit

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	_ db.DB      = (*DB)(nil)
	_ db.Tx      = (*Tx)(nil)
	_ db.Querier = (*Tx)(nil)
	_ db.Prober  = (*DB)(nil)
)

var errNoSQL = errors.New("testkit: fake db executes no SQL")

// Tx is a fake transaction: commit hooks run after fn returns nil; no SQL is executed.
type Tx struct{ hooks []func(context.Context) }

func (t *Tx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errNoSQL
}

func (t *Tx) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, errNoSQL }

func (t *Tx) QueryRow(context.Context, string, ...any) pgx.Row { return errRow{} }

func (t *Tx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return noBatch{} }

func (t *Tx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errNoSQL
}

func (t *Tx) OnCommit(f func(context.Context)) { t.hooks = append(t.hooks, f) }

func (t *Tx) Raw() pgx.Tx { return nil }

// noBatch reports errNoSQL from every operation instead of panicking on a nil value.
type noBatch struct{}

func (noBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, errNoSQL }
func (noBatch) Query() (pgx.Rows, error)         { return nil, errNoSQL }
func (noBatch) QueryRow() pgx.Row                { return errRow{} }
func (noBatch) Close() error                     { return errNoSQL }
func (noBatch) Tx() pgx.Tx                       { return nil }

type errRow struct{}

func (errRow) Scan(...any) error { return errNoSQL }

// DB runs callbacks against a fake Tx.
type DB struct{}

func (d *DB) WithTx(ctx context.Context, _ db.TxOptions, fn func(context.Context, db.Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tx := &Tx{}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, h := range tx.hooks {
		h(ctx)
	}
	return nil
}

func (d *DB) Read(ctx context.Context, fn func(context.Context, db.Querier) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn(ctx, &Tx{})
}

func (d *DB) Prober() db.Prober { return d }

func (d *DB) Probe(context.Context) db.Status { return db.Status{Mode: "pg", Reachable: true} }

func (d *DB) Close() {}
