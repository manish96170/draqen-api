package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	rollbackTimeout = 5 * time.Second
	hookTimeout     = 5 * time.Second
)

var errIsolation = errors.New("db: unknown isolation level")

// txn is the Tx handed to callbacks: the pgx transaction plus the OnCommit hooks of this attempt (a retry starts with none).
type txn struct {
	pgx.Tx
	Parts
	mu    sync.Mutex
	hooks []func(context.Context)
}

func (t *txn) OnCommit(f func(context.Context)) {
	t.mu.Lock()
	t.hooks = append(t.hooks, f)
	t.mu.Unlock()
}

func (t *txn) Raw() pgx.Tx { return t.Tx }

// runHooks runs after a successful commit, in registration order; a panicking hook is logged and does not stop the others or the caller.
func (t *txn) runHooks(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), hookTimeout)
	defer cancel()
	t.mu.Lock()
	hooks := t.hooks
	t.mu.Unlock()
	for _, h := range hooks {
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.ErrorContext(ctx, "db: OnCommit hook panicked", "panic_type", fmt.Sprintf("%T", r))
				}
			}()
			h(ctx)
		}()
	}
}

type txPlan struct {
	pool      pool
	system    bool
	actor     txActor
	limits    txLimits
	timeout   time.Duration
	txo       pgx.TxOptions
	retries   int
	transport int
}

func (d *impl) plan(ctx context.Context, o TxOptions) (p txPlan, err error) {
	p = txPlan{pool: d.primary, limits: d.limits, retries: retryBudget(o), transport: transportLimit, timeout: o.Timeout}
	if o.Retry < 0 {
		p.transport = 0
	}
	if p.timeout <= 0 {
		p.timeout = d.limits.Wall
	}
	switch o.Isolation {
	case "", pgx.ReadCommitted, pgx.RepeatableRead, pgx.Serializable, pgx.ReadUncommitted:
	default:
		return p, errIsolation
	}
	p.txo = pgx.TxOptions{IsoLevel: o.Isolation, AccessMode: pgx.ReadWrite}
	if p.txo.IsoLevel == "" {
		p.txo.IsoLevel = pgx.ReadCommitted
	}
	if o.ReadOnly {
		p.txo.AccessMode = pgx.ReadOnly
	}
	p.system = o.System || d.cfg.Profile == ProfileMigrate
	if o.System && d.cfg.Profile != ProfileMigrate {
		if d.system == nil {
			return p, ErrNoSystemPool
		}
		p.pool = d.system
	}
	if p.system {
		p.actor.ws = o.Workspace
		return p, nil
	}
	p.actor, err = resolveActor(ctx, o)
	return p, err
}

// WithTx implements F00 8.3: begin, app.set_context as the first statement, fn, commit; 40001 and 40P01 retry up to the budget, one
// transport failure retries the whole transaction when no commit was sent; OnCommit hooks run only after a successful commit.
func (d *impl) WithTx(ctx context.Context, o TxOptions, fn func(context.Context, Tx) error) error {
	p, err := d.plan(ctx, o)
	if err != nil {
		return err
	}
	serial, transport := 0, p.transport
	for {
		sent, err := d.attempt(ctx, p, fn)
		if err == nil || ctx.Err() != nil {
			return err
		}
		switch {
		case isSerialization(err) && serial < p.retries:
			serial++
			if d.wait(ctx, d.backoff(txBackoffBase, serial)) != nil {
				return err
			}
		case !sent && transport > 0 && isTransport(d.cfg.Mode, err):
			transport--
			if d.wait(ctx, d.backoff(txBackoffBase, 1)) != nil {
				return err
			}
		default:
			return err
		}
	}
}

func (d *impl) attempt(ctx context.Context, p txPlan, fn func(context.Context, Tx) error) (sent bool, err error) {
	actx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	tx, err := d.begin(actx, p)
	if err != nil {
		return false, err
	}
	defer func() {
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(actx), rollbackTimeout)
		defer rcancel()
		_ = tx.Rollback(rctx) // no-op after Commit; also the path of a panic in fn, which keeps unwinding
	}()
	cctx, err := d.enter(actx, tx, p)
	if err != nil {
		return false, err
	}
	t := &txn{Tx: tx}
	if f := txFenceFrom(cctx); f != nil && !p.system && p.txo.AccessMode != pgx.ReadOnly {
		if err := f(cctx, t); err != nil {
			return false, err
		}
	}
	if err := fn(cctx, t); err != nil {
		return false, err
	}
	if err := t.RunBeforeCommit(cctx); err != nil {
		return false, err
	}
	if err := tx.Commit(actx); err != nil {
		return true, err
	}
	t.runHooks(ctx)
	return true, nil
}
