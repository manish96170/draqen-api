package ratelimit

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// txMem is a TxStore on the memStore arithmetic whose effect is undone when the fake transaction rolls back, like the database function.
type txMem struct {
	mu      sync.Mutex
	inner   *memStore
	fail    error
	calls   int
	batches [][]string // per MergeTx call, the batch ids
	spaces  [][]uuid.UUID
	snap    func()
}

func newTxMem(clk clock.Clock) *txMem { return &txMem{inner: newMem(clk)} }

func (s *txMem) stage() {
	lvl, seen, rows := maps.Clone(s.inner.lvl), maps.Clone(s.inner.seen), slices.Clone(s.inner.rows)
	if s.snap == nil {
		s.snap = func() { s.inner.lvl, s.inner.seen, s.inner.rows = lvl, seen, rows }
	}
}

func (s *txMem) MergeTx(ctx context.Context, d []Delta) ([]Merged, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.stage()
	var ids []string
	var wss []uuid.UUID
	for _, x := range d {
		ids, wss = append(ids, x.Batch), append(wss, x.Key.Workspace)
	}
	s.batches, s.spaces = append(s.batches, ids), append(s.spaces, wss)
	if s.fail != nil {
		return nil, s.fail
	}
	return s.inner.Merge(ctx, d)
}

func (s *txMem) AddUsageTx(ctx context.Context, r []UsageRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	return s.inner.AddUsage(ctx, r)
}

func (s *txMem) rollback() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snap != nil {
		s.snap()
	}
	s.snap = nil
}

func (s *txMem) commit() { s.mu.Lock(); s.snap = nil; s.mu.Unlock() }

// fakeTx is a transaction that hosts the before-commit and commit hooks and records the statements it was given.
type fakeTx struct {
	db.Parts
	ws    uuid.UUID
	write bool
	st    *txMem
	hooks []func(context.Context)
	stmts []string
}

func (f *fakeTx) OnCommit(h func(context.Context)) { f.hooks = append(f.hooks, h) }
func (f *fakeTx) Raw() pgx.Tx                      { return nil }
func (f *fakeTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (f *fakeTx) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, nil }
func (f *fakeTx) QueryRow(context.Context, string, ...any) pgx.Row        { return nil }
func (f *fakeTx) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}

func (f *fakeTx) SendBatch(_ context.Context, b *pgx.Batch) pgx.BatchResults {
	for _, q := range b.QueuedQueries {
		f.stmts = append(f.stmts, q.SQL)
	}
	return fakeBR{}
}

type fakeBR struct{}

func (fakeBR) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, nil }
func (fakeBR) Query() (pgx.Rows, error)         { return nil, nil }
func (fakeBR) QueryRow() pgx.Row                { return nil }
func (fakeBR) Close() error                     { return nil }
func (fakeBR) Tx() pgx.Tx                       { return nil }

func (f *fakeTx) ctx() context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: f.ws, Writes: f.write, Q: f, Simulated: true})
}

// finish runs the before-commit hooks and then commits (the OnCommit hooks run) or rolls back (they never run).
func (f *fakeTx) finish(t testing.TB, commit bool) {
	t.Helper()
	if err := f.RunBeforeCommit(f.ctx()); err != nil {
		t.Fatalf("before-commit hook failed the transaction: %v", err)
	}
	if !commit {
		f.st.rollback()
		return
	}
	f.st.commit()
	for _, h := range f.hooks {
		h(f.ctx())
	}
}

func newTxEngine(t testing.TB, clk clock.Clock, st *txMem, mod func(*Config)) *Engine {
	t.Helper()
	c := Config{Clock: clk, TxStore: st, FlushAfter: 1 << 30, Defaults: map[SubjectKind]Limits{"user": {100, 0}}}
	if mod != nil {
		mod(&c)
	}
	c.Metrics = &counter{}
	e, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (st *txMem) newTx(ws uuid.UUID) *fakeTx { return &fakeTx{ws: ws, write: true, st: st} }

var errDown = errors.New("limiter down")

// total is the sum of the stored levels of ws over every bucket (each admit charges the same cost to each of its buckets).
func (st *txMem) total(ws uuid.UUID) (n float64) {
	for k, m := range st.inner.lvl {
		if k.Workspace == ws {
			n += m.Level
		}
	}
	return n
}
