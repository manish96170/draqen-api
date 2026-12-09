package authz

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var (
	// ErrNotConfigured: New was given a nil dependency; every call fails instead of guessing.
	ErrNotConfigured = errors.New("authz: dependency missing in Deps (Snapshots, Entitlements, Settings, Clock, Registry)")
	// ErrForeignWorkspace: the actor's workspace is not the workspace of the transaction in ctx.
	ErrForeignWorkspace = errors.New("authz: actor workspace differs from the transaction workspace")
	// ErrBadSnapshot: the loader returned a snapshot of another workspace or member, or incomplete data.
	ErrBadSnapshot = errors.New("authz: snapshot does not match the requested workspace or member")
)

type engine struct {
	d   Deps
	c   *cache
	bad error
}

// New builds the authorizer (resolution of 01 4.2 steps 1-12). A nil dependency yields an Authorizer whose methods all return
// ErrNotConfigured.
func New(deps Deps) Authorizer {
	e := &engine{d: deps, c: newCache()}
	if deps.Snapshots == nil || deps.Entitlements == nil || deps.Settings == nil || deps.Clock == nil || deps.Registry == nil {
		e.bad = ErrNotConfigured
	}
	return e
}

func (e *engine) Invalidate(ws uuid.UUID) { e.c.invalidate(ws) }

func (e *engine) InvalidateActor(ws, user uuid.UUID) { e.c.invalidateActor(ws, user) }

// run is the state of one resolution.
type run struct {
	e     *engine
	ctx   context.Context
	actor reqctx.Actor
	atom  string
	info  AtomInfo
	ref   atomRef
	res   Scope
	ti    db.TxInfo
	ws    *wsIndex
	as    *ActorSnapshot
	steps []string
	depth int
	// planning: compile for Plan, where the resource is a row column and a team restriction becomes a term.
	planning bool
	// ownerExc: the conditional gate passed through the Owner exception with its setting off. condDenied: the conditional gate denied.
	ownerExc, condDenied bool
}

func (r *run) step(s string) { r.steps = append(r.steps, s) }

func (r *run) deny(reason string) Decision { return Decision{Reason: reason} }

func (e *engine) newRun(ctx context.Context, actor reqctx.Actor, atom string, res Scope) (*run, bool) {
	info, ref, ok := e.lookup(atom)
	return &run{e: e, ctx: ctx, actor: actor, atom: atom, info: info, ref: ref, res: res}, ok
}

// decide returns the decision, the 01 4.2 steps that fired and the atom row (for the audit level).
func (e *engine) decide(ctx context.Context, actor reqctx.Actor, atom string, res Scope) (Decision, *run, error) {
	if e.bad != nil {
		return Decision{}, nil, e.bad
	}
	r, known := e.newRun(ctx, actor, atom, res)
	if !known {
		if err := r.txGuard(); err != nil {
			return Decision{}, r, err
		}
		r.step("11.no_grant")
		return r.deny("no_grant"), r, nil
	}
	d, err := r.resolve()
	if err != nil {
		return Decision{}, r, err
	}
	d = r.live(d)
	d.OwnerException = d.Allow && r.ownerExc
	return d, r, nil
}

func (e *engine) Can(ctx context.Context, actor reqctx.Actor, atom string, res Scope) (Decision, error) {
	d, r, err := e.decide(ctx, actor, atom, res)
	if err != nil {
		return Decision{}, err
	}
	if !d.Allow {
		if aerr := e.auditDenied(ctx, actor, r, d); aerr != nil {
			return d, aerr
		}
	}
	return d, nil
}

func (r *run) resolve() (Decision, error) {
	if d, stop, err := r.enterLive(); stop || err != nil {
		return d, err
	}
	if err := r.load(); err != nil {
		return Decision{}, err
	}
	return r.layers()
}

// enter handles what needs no snapshot: instance atoms, system actors and the transaction checks. stop reports a finished resolution.
func (r *run) enter() (Decision, bool, error) {
	if r.info.Instance {
		r.step("2.entitlement")
		if r.actor.IsInstanceAdmin && r.actor.WorkspaceID == uuid.Nil {
			return Decision{Allow: true, Reason: "ok", Matched: []Match{{Source: "instance_admin"}}}, true, nil
		}
		return r.deny("no_grant"), true, nil
	}
	ti, ok := db.TxInfoFrom(r.ctx)
	if r.actor.IsSystem() {
		if r.actor.WorkspaceID == uuid.Nil || (ok && ti.Workspace != r.actor.WorkspaceID) {
			return r.deny("no_grant"), true, nil
		}
		r.step("1.gate")
		return Decision{Allow: true, Reason: "ok", Matched: []Match{{Source: "system"}}}, true, nil
	}
	if !ok || ti.Q == nil {
		return Decision{}, true, ErrNoTxContext
	}
	if r.actor.WorkspaceID == uuid.Nil || ti.Workspace != r.actor.WorkspaceID {
		return Decision{}, true, ErrForeignWorkspace
	}
	if r.actor.UserID == uuid.Nil {
		r.step("1.gate")
		return r.deny("no_grant"), true, nil
	}
	r.ti = ti
	return Decision{}, false, nil
}

// txGuard is the boundary of iface.go: a non-system method outside a transaction is ErrNoTxContext, whatever the atom. An instance
// principal (no workspace) is the one actor that needs no tenant transaction.
func (r *run) txGuard() error {
	if r.actor.IsSystem() || (r.actor.IsInstanceAdmin && r.actor.WorkspaceID == uuid.Nil) {
		return nil
	}
	if ti, ok := db.TxInfoFrom(r.ctx); !ok || ti.Q == nil {
		return ErrNoTxContext
	}
	return nil
}
