//go:build dbtest

package eventqueue_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// faultDB fails every statement whose text contains the current fragment, in every transaction it opens; the error text carries the marker.
type faultDB struct {
	db.DB
	on   atomic.Pointer[string]
	hits atomic.Int64
	mu   sync.Mutex
	log  []string // every statement of a System transaction (the relay's reads of the system role)
}

func (f *faultDB) system(sql string) {
	f.mu.Lock()
	f.log = append(f.log, sql)
	f.mu.Unlock()
}

func newFault(d db.DB, on string) *faultDB {
	f := &faultDB{DB: d}
	f.set(on)
	return f
}

func (f *faultDB) set(on string) { f.on.Store(&on) }

func (f *faultDB) hit(sql string) bool {
	if on := *f.on.Load(); on != "" && strings.Contains(sql, on) {
		f.hits.Add(1)
		return true
	}
	return false
}

var errInjected = errors.New("injected read failure " + marker)

type errRow struct{}

func (errRow) Scan(...any) error { return errInjected }

type errBatch struct{ pgx.BatchResults }

func (errBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, errInjected }
func (errBatch) Query() (pgx.Rows, error)         { return nil, errInjected }
func (errBatch) QueryRow() pgx.Row                { return errRow{} }
func (errBatch) Close() error                     { return nil }

type faultTx struct {
	db.Tx
	f   *faultDB
	sys bool
}

func (f *faultDB) WithTx(ctx context.Context, o db.TxOptions, fn func(context.Context, db.Tx) error) error {
	return f.DB.WithTx(ctx, o, func(ctx context.Context, tx db.Tx) error { return fn(ctx, faultTx{tx, f, o.System}) })
}

func (t faultTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, it := range b.QueuedQueries {
		if t.sys {
			t.f.system(it.SQL)
		}
		if t.f.hit(it.SQL) {
			return errBatch{}
		}
	}
	return t.Tx.SendBatch(ctx, b)
}
