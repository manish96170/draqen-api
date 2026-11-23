package db

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// fakePool implements pool without a database.
type fakePool struct {
	mu             sync.Mutex
	log            []string
	txs            []*fakeTx
	opts           []pgx.TxOptions
	beginErr       func(i int) error
	ctxErr         func(attempt int) error
	commitErr      func(attempt int) error
	roles, subject int64
	committed      int
	rollbacks      int
	begins         int
	roleRows       [][]any
	roleErr        error
	closed         bool
}

func (f *fakePool) begin(_ context.Context, o pgx.TxOptions) (pgx.Tx, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.begins
	f.begins++
	if f.beginErr != nil {
		if err := f.beginErr(i); err != nil {
			return nil, err
		}
	}
	t := &fakeTx{f: f, n: len(f.txs)}
	f.txs = append(f.txs, t)
	f.opts = append(f.opts, o)
	f.log = append(f.log, "begin")
	return t, nil
}

func (f *fakePool) ping(context.Context) error { return f.roleErr }
func (f *fakePool) stat() poolStat             { return poolStat{Idle: 1, InUse: 2, Max: 5} }
func (f *fakePool) close()                     { f.closed = true }
func (f *fakePool) querier(context.Context) (Querier, error) {
	return fakeQuerier{f: f}, nil
}

type fakeQuerier struct {
	Querier
	f *fakePool
}

func (q fakeQuerier) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	if q.f.roleErr != nil {
		return nil, q.f.roleErr
	}
	return &fakeRows{data: q.f.roleRows}, nil
}

func (q fakeQuerier) QueryRow(context.Context, string, ...any) pgx.Row {
	return row{vals: []any{"16.2", false}}
}

type fakeRows struct {
	pgx.Rows
	data [][]any
	i    int
}

func (r *fakeRows) Next() bool { r.i++; return r.i <= len(r.data) }
func (r *fakeRows) Close()     {}
func (r *fakeRows) Err() error { return nil }
func (r *fakeRows) Scan(dest ...any) error {
	for i, d := range dest {
		switch p := d.(type) {
		case *string:
			*p = r.data[r.i-1][i].(string)
		case *bool:
			*p = r.data[r.i-1][i].(bool)
		}
	}
	return nil
}

var _ pool = (*fakePool)(nil)

// newImpl builds a DB over fake pools without Open; sleeps are recorded, not waited.
func newImpl(mode Mode, profile Profile, app, sys *fakePool) (*impl, *[]time.Duration) {
	var sleeps []time.Duration
	var sm sync.Mutex
	d := &impl{cfg: Config{Mode: mode, Profile: profile, AcquireTimeout: time.Second, ConnectTimeout: time.Second, WakeRetries: 3},
		clk: clock.Fake(time.Unix(0, 0)), limits: limitsFor(profile, 10*time.Second), rnd: func() float64 { return 1 }}
	d.primary = app
	if sys != nil {
		d.system = sys
	}
	d.sleep = func(_ context.Context, dur time.Duration) error {
		sm.Lock()
		sleeps = append(sleeps, dur)
		sm.Unlock()
		return nil
	}
	d.roles.done = true
	return d, &sleeps
}

func actorCtx(ws, user uuid.UUID) context.Context {
	a := reqctx.Actor{WorkspaceID: ws, UserID: user, MemberType: "internal", ActorType: "user"}
	return reqctx.WithActor(context.Background(), a)
}

var errBoom = errors.New("boom")
