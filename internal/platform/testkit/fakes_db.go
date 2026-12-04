package testkit

import (
	"context"
	"errors"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var (
	_ db.DB            = (*DB)(nil)
	_ db.Tx            = (*Tx)(nil)
	_ db.Participating = (*Tx)(nil)
	_ db.Querier       = (*Tx)(nil)
	_ db.Prober        = (*DB)(nil)
)

var errNoSQL = errors.New("testkit: fake db executes no SQL")

// Tx is a fake transaction: no SQL runs. Stage registers a transactional effect (business change, idempotency checkpoint) that is applied
// when the callback returns nil, all or nothing, and discarded on error or panic; OnCommit hooks run after a successful commit.
type Tx struct {
	db.Parts
	mu     sync.Mutex
	hooks  []func(context.Context)
	stages []func() (undo func(), err error)
	sealed bool
}

// Stage registers apply, run at commit. It returns an undo for the all-or-nothing rule, or an error that aborts the commit.
func (t *Tx) Stage(apply func() (undo func(), err error)) {
	t.mu.Lock()
	t.stages = append(t.stages, apply)
	t.mu.Unlock()
}

// MarkSealed records that events Seal ran in this transaction (testkit.Emitter does it when bound); Sealed reports it.
func (t *Tx) MarkSealed() { t.mu.Lock(); t.sealed = true; t.mu.Unlock() }

func (t *Tx) Sealed() bool { t.mu.Lock(); defer t.mu.Unlock(); return t.sealed }

func (t *Tx) commit(ctx context.Context) error {
	t.mu.Lock()
	stages, hooks := t.stages, t.hooks
	t.mu.Unlock()
	var undos []func()
	for _, st := range stages {
		undo, err := st()
		if err != nil {
			for i := len(undos) - 1; i >= 0; i-- {
				undos[i]()
			}
			return err
		}
		if undo != nil {
			undos = append(undos, undo)
		}
	}
	for _, h := range hooks {
		h(ctx)
	}
	return nil
}

func (t *Tx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errNoSQL
}

func (t *Tx) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, errNoSQL }

func (t *Tx) QueryRow(context.Context, string, ...any) pgx.Row { return errRow{} }

func (t *Tx) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return noBatch{} }

func (t *Tx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, errNoSQL
}

func (t *Tx) OnCommit(f func(context.Context)) {
	t.mu.Lock()
	t.hooks = append(t.hooks, f)
	t.mu.Unlock()
}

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

// DB runs callbacks against a fake Tx. Like the real WithTx it reads the epoch pair of the member As (from Members) at the start of EACH
// transaction and hands it to the callback in db.TxInfo; System transactions carry no pair.
type DB struct {
	Members *Members
	As      reqctx.Actor
}

func (d *DB) enter(ctx context.Context, opts db.TxOptions, tx *Tx) context.Context {
	ws := opts.Workspace
	if ws == ([16]byte{}) {
		ws = d.As.WorkspaceID
	}
	ti := db.TxInfo{Workspace: ws, User: d.As.UserID, Q: tx, Writes: !opts.ReadOnly, Simulated: true}
	if d.Members != nil && !opts.System {
		ti.Epochs = d.Members.Epochs(ws, d.As.UserID)
	}
	return db.WithTxInfo(ctx, ti)
}

func (d *DB) WithTx(ctx context.Context, opts db.TxOptions, fn func(context.Context, db.Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tx := &Tx{}
	cctx := d.enter(ctx, opts, tx)
	if err := fn(cctx, tx); err != nil {
		return err
	}
	if err := tx.RunBeforeCommit(cctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return tx.commit(ctx)
}

func (d *DB) Read(ctx context.Context, fn func(context.Context, db.Querier) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tx := &Tx{}
	return fn(d.enter(ctx, db.TxOptions{ReadOnly: true}, tx), tx)
}

func (d *DB) Prober() db.Prober { return d }

func (d *DB) Probe(context.Context) db.Status { return db.Status{Mode: "pg", Reachable: true} }

func (d *DB) Close() {}
