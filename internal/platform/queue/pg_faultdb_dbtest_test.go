//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var errInjected = errors.New("injected read failure")

// faultDB fails every statement whose text contains on, in any transaction it opens (a read error injected into the claim or the load).
type faultDB struct {
	db.DB
	on   string
	err  error // default errInjected
	hits atomic.Int64
}

// connFailure is a connection-class failure (SQLSTATE 08006): infrastructure, not a property of the row.
var connFailure = &pgconn.PgError{Code: "08006", Message: "connection failure"}

func (f *faultDB) failure() error {
	if f.err != nil {
		return f.err
	}
	return errInjected
}

type errRow struct{ err error }

func (e errRow) Scan(...any) error { return e.err }

type faultTx struct {
	db.Tx
	f *faultDB
}

func (f *faultDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return f.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, faultTx{tx, f}) })
}

func (t faultTx) hit(sql string) bool {
	if strings.Contains(sql, t.f.on) {
		t.f.hits.Add(1)
		return true
	}
	return false
}

type errBatch struct {
	pgx.BatchResults
	err error // nil = errInjected
}

func (e errBatch) get() error {
	if e.err != nil {
		return e.err
	}
	return errInjected
}
func (e errBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, e.get() }
func (e errBatch) Query() (pgx.Rows, error)         { return nil, e.get() }
func (e errBatch) QueryRow() pgx.Row                { return errRow{e.get()} }
func (errBatch) Close() error                       { return nil }

func (t faultTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, it := range b.QueuedQueries {
		if t.hit(it.SQL) {
			return errBatch{err: t.f.err}
		}
	}
	return t.Tx.SendBatch(ctx, b)
}

func (t faultTx) QueryRow(ctx context.Context, sql string, a ...any) pgx.Row {
	if t.hit(sql) {
		return errRow{t.f.failure()}
	}
	return t.Tx.QueryRow(ctx, sql, a...)
}

func (t faultTx) Query(ctx context.Context, sql string, a ...any) (pgx.Rows, error) {
	if t.hit(sql) {
		return nil, t.f.failure()
	}
	return t.Tx.Query(ctx, sql, a...)
}

func (t faultTx) Exec(ctx context.Context, sql string, a ...any) (pgconn.CommandTag, error) {
	if t.hit(sql) {
		return pgconn.CommandTag{}, t.f.failure()
	}
	return t.Tx.Exec(ctx, sql, a...)
}
