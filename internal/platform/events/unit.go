package events

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Unit is the emission unit of one transaction; safe for concurrent use, though a transaction is sequential.
type Unit struct {
	mu      sync.Mutex
	tx      db.Tx
	opts    UnitOpts
	group   uuid.UUID
	bound   bool
	base    context.Context // ctx of the first bind, used by the ctx-less compat path only
	err     error           // sticky: a failed statement dooms the transaction
	deps    Deps
	ws      uuid.UUID
	chain   uuid.UUID
	events  []*entry
	changes []*changeRow
	sealed  bool
	syncID  int64
}

func newUnit(tx db.Tx, o UnitOpts) *Unit {
	g := o.ChangeGroupID
	if g == uuid.Nil {
		g = ids.New()
	}
	return &Unit{tx: tx, opts: o, group: g}
}

// Begin starts the emission unit of tx. Nothing is allocated here or in Emit; the sync_id is allocated by Seal (see Emitter).
// A second Begin on a transaction whose Unit already staged something returns a Unit that refuses every call.
func Begin(ctx context.Context, tx db.Tx, opts UnitOpts) *Unit {
	u := newUnit(tx, opts)
	if !comparable(tx) {
		u.err = errBadTx
		return u
	}
	reg.Lock()
	old, had := reg.m[tx]
	reg.Unlock()
	if had && old.u.used() {
		u.err = bad("a Unit already started on this transaction")
		return u
	}
	register(tx, u, clockNow(ctx))
	u.bind(ctx)
	return u
}

// From returns the Unit stored on tx (created lazily; compat path of the outbox aliases); it binds to the first ctx that emits.
func From(tx db.Tx) *Unit {
	if !comparable(tx) {
		u := newUnit(tx, UnitOpts{})
		u.err = errBadTx
		return u
	}
	reg.Lock()
	e, ok := reg.m[tx]
	reg.Unlock()
	if ok {
		return e.u
	}
	u := newUnit(tx, UnitOpts{})
	register(tx, u, clockNow(context.Background()))
	return u
}

func (u *Unit) used() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.sealed || len(u.events) > 0 || u.err != nil
}

// bind resolves workspace and deps once from the first ctx; the workspace must be the one set_context set for this transaction.
func (u *Unit) bind(ctx context.Context) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.bindLocked(ctx)
}

func (u *Unit) bindLocked(ctx context.Context) {
	if u.bound || u.err != nil {
		return
	}
	u.bound, u.deps, u.base = true, depsFrom(ctx), context.WithoutCancel(ctx)
	ti, ok := db.TxInfoFrom(ctx)
	if !ok {
		u.err = ErrNoTxContext
		return
	}
	u.ws = u.opts.Workspace
	if u.ws == uuid.Nil {
		u.ws = ti.Workspace
	}
	if u.ws == uuid.Nil {
		if a, ok := reqctx.ActorFrom(ctx); ok {
			u.ws = a.WorkspaceID
		}
	}
	if u.ws == uuid.Nil || u.ws != ti.Workspace {
		u.err = ErrForeignWorkspace
	}
}

func (u *Unit) ChangeGroupID() uuid.UUID { return u.group }

// SyncID returns the allocated id; sealed is false before Seal.
func (u *Unit) SyncID() (int64, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.syncID, u.sealed
}

func clockNow(ctx context.Context) time.Time { return clock.From(ctx).Now() }

// EmitCompat is the ctx-less path of outbox.Write: it needs a Unit bound by an earlier call with a ctx (Begin or a prior Emit).
func (u *Unit) EmitCompat(ev Event) error {
	u.mu.Lock()
	base, ok := u.base, u.bound
	u.mu.Unlock()
	if !ok {
		return ErrNoTxContext
	}
	return u.Emit(base, ev)
}
