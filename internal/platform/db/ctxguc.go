package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var (
	// ErrNoActor: a tenant transaction needs an actor in the ctx or TxOptions.Workspace; without one nothing runs (fail closed).
	ErrNoActor = errors.New("db: no actor in context for a tenant transaction")
	// ErrBadActor: member or actor type outside the closed vocabulary of data-model/01 3.0.1.
	ErrBadActor = errors.New("db: actor has an unknown member type or actor type")
	// ErrNoSystemPool: System transactions need a system pool; the api profile has none.
	ErrNoSystemPool = errors.New("db: no system pool in this profile")
)

var memberTypes = map[string]bool{"internal": true, "customer": true, "guest": true}

var actorTypes = map[string]bool{"user": true, "api_key": true, "app": true, "rule": true, "loop": true, "integration": true,
	"sync": true, "import": true, "system": true, "share_link": true}

// setContextSQL is the single statement that opens every tenant transaction: app.set_context (workspace, user, member type, actor type)
// returns the epoch pair in the same round trip (DEC-2), and the per-transaction timeouts follow in the same statement because FROM runs
// first. The tuple shape of set_context is an owner question (see the PR); U45 extends the argument list in ctxepoch.go.
const setContextSQL = `SELECT s.roles_epoch, s.authz_epoch, set_config('statement_timeout', $5, true), set_config('lock_timeout', $6, true),
 set_config('idle_in_transaction_session_timeout', $7, true) FROM app.set_context($1, $2, $3, $4, $8, $9) AS s`

// timeoutsSQL is the System and migrate variant: no tenant GUCs, only the timeouts.
const timeoutsSQL = `SELECT set_config('statement_timeout', $1, true), set_config('lock_timeout', $2, true),
 set_config('idle_in_transaction_session_timeout', $3, true)`

type txActor struct {
	ws, user, viewAs   uuid.UUID
	memberType, actorT string
}

// resolveActor implements the actor rule of F00 8.3: the actor of the ctx, or the system actor of opts.Workspace. A request that carries
// neither a workspace nor a user is refused here instead of reaching the database with empty GUCs.
func resolveActor(ctx context.Context, opts TxOptions) (txActor, error) {
	a, ok := reqctx.ActorFrom(ctx)
	if !ok && opts.Workspace == uuid.Nil {
		return txActor{}, ErrNoActor
	}
	if opts.Workspace != uuid.Nil {
		a = a.System(opts.Workspace)
	}
	if !memberTypes[string(a.MemberType)] || !actorTypes[string(a.ActorType)] {
		return txActor{}, fmt.Errorf("%w: %q/%q", ErrBadActor, a.MemberType, a.ActorType)
	}
	if a.WorkspaceID == uuid.Nil && a.UserID == uuid.Nil {
		return txActor{}, ErrNoActor
	}
	return txActor{ws: a.WorkspaceID, user: a.UserID, viewAs: a.ViewAsID, memberType: string(a.MemberType), actorT: string(a.ActorType)}, nil
}

func nilIfZero(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

func ms(l int64) string { return strconv.FormatInt(l, 10) }

// enter runs the first statement of an attempt and returns the ctx for the callback, carrying db.TxInfo of THIS transaction.
func (d *impl) enter(ctx context.Context, tx pgx.Tx, p txPlan) (context.Context, error) {
	ti := TxInfo{Q: querierOnly{tx}, Writes: p.txo.AccessMode != pgx.ReadOnly}
	l := p.limits
	t := [3]string{ms(l.Stmt.Milliseconds()), ms(l.Lock.Milliseconds()), ms(l.IdleTx.Milliseconds())}
	var s1, s2, s3 string
	if p.system {
		ti.Workspace = p.actor.ws
		if l.Stmt == 0 {
			return WithTxInfo(ctx, ti), nil
		}
		err := tx.QueryRow(ctx, timeoutsSQL, t[0], t[1], t[2]).Scan(&s1, &s2, &s3)
		return WithTxInfo(ctx, ti), err
	}
	var roles, subject pgtype.Int8
	err := tx.QueryRow(ctx, setContextSQL, nilIfZero(p.actor.ws), nilIfZero(p.actor.user), p.actor.memberType, p.actor.actorT,
		t[0], t[1], t[2], nilIfZero(p.actor.viewAs), false).Scan(&roles, &subject, &s1, &s2, &s3)
	if err != nil {
		return ctx, err
	}
	ti.Workspace, ti.User = p.actor.ws, p.actor.user
	ti.Epochs = reqctx.Epochs{Roles: roles.Int64, Subject: subject.Int64}
	return WithTxInfo(ctx, ti), nil
}

// querierOnly hides Commit, Rollback and Raw from code that only received a Querier (Read callbacks and TxInfo.Q).
type querierOnly struct{ Querier }
