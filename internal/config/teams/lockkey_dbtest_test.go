//go:build dbtest

package teams_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/config/teams"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

const lockedAt = `SELECT coalesce(key_locked_at::text, 'unset') FROM teams WHERE id = $1`

func (r *rig) lockErr(user, team uuid.UUID) error {
	return r.h.WithTx(r.as(r.ws, user), db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		return r.svc.LockKey(ctx, tx.Raw(), r.ws, team)
	})
}

func TestLockKeySetsOnce(t *testing.T) {
	r := newRig(t, "l1")
	a := r.mustCreate(t, "LKA", false, nil)
	r.lock(t, r.adm, a.ID)
	first := r.scalar(t, lockedAt, a.ID)
	if first == "unset" {
		t.Fatal("not set")
	}
	time.Sleep(20 * time.Millisecond)
	r.lock(t, r.adm, a.ID)
	if got := r.scalar(t, lockedAt, a.ID); got != first {
		t.Fatalf("second call moved the timestamp: %s -> %s", first, got)
	}
}

func TestLockKeyRollbackLeavesUnset(t *testing.T) {
	r := newRig(t, "l2")
	a := r.mustCreate(t, "LKA", false, nil)
	boom := errors.New("later step failed")
	err := r.h.WithTx(r.as(r.ws, r.adm), db.TxOptions{Workspace: r.ws, Retry: 0}, func(ctx context.Context, tx db.Tx) error {
		if err := r.svc.LockKey(ctx, tx.Raw(), r.ws, a.ID); err != nil {
			return err
		}
		return boom
	})
	is(t, err, boom)
	if got := r.scalar(t, lockedAt, a.ID); got != "unset" {
		t.Fatalf("rollback left %s", got)
	}
}

func TestLockKeyFailsClosed(t *testing.T) {
	r := newRig(t, "l3")
	pub := r.mustCreate(t, "PUB", false, nil)
	priv := r.mustCreate(t, "PRV", true, nil)
	is(t, r.lockErr(r.adm, uuid.New()), teams.ErrNotFound)
	is(t, r.lockErr(r.adm, uuid.Nil), teams.ErrTenantMismatch)
	r.members.Revoke(r.ws, r.dev, "team.private.view_all")
	is(t, r.lockErr(r.dev, priv.ID), teams.ErrNotFound) // hidden team looks absent
	r.members.Revoke(r.ws, r.out, "issue.create")
	is(t, r.lockErr(r.out, pub.ID), teams.ErrNoAuthority) // no issue.create authority
	// a transaction other than the one of ctx: ctx of workspace A, querier of a second transaction
	err := r.h.WithTx(r.as(r.ws, r.adm), db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		other := r.tdb.Pool()
		c, err := other.Begin(ctx)
		if err != nil {
			return err
		}
		defer c.Rollback(ctx)
		return r.svc.LockKey(ctx, c, r.ws, pub.ID)
	})
	is(t, err, teams.ErrTenantMismatch)
	// no actor
	e2 := r.h.WithTx(r.as(r.ws, r.adm), db.TxOptions{Workspace: r.ws}, func(_ context.Context, tx db.Tx) error {
		return r.svc.LockKey(context.Background(), tx.Raw(), r.ws, pub.ID)
	})
	is(t, e2, teams.ErrNoActor)
	for _, id := range []uuid.UUID{pub.ID, priv.ID} {
		if r.scalar(t, lockedAt, id) != "unset" {
			t.Fatal("a refused call set the lock")
		}
	}
}

func TestLockKeyDeletedTeamIsUnknown(t *testing.T) {
	r := newRig(t, "l4")
	a := r.mustCreate(t, "LKA", false, nil)
	r.owner(t, `UPDATE teams SET deleted_at = now() WHERE id = '`+a.ID.String()+`'`)
	is(t, r.lockErr(r.adm, a.ID), teams.ErrNotFound)
}
