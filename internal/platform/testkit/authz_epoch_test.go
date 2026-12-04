package testkit

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var member = reqctx.Actor{WorkspaceID: ws, UserID: uuid.MustParse("00000000-0000-0000-0000-0000000000aa")}

func canIn(t *testing.T, d *DB, a *Authorizer, atom string) bool {
	t.Helper()
	var allow bool
	err := d.WithTx(ctx, db.TxOptions{}, func(c context.Context, _ db.Tx) error {
		dec, err := a.Can(c, member, atom, authz.Scope{})
		allow = dec.Allow
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return allow
}

// The revocation lands after the first transaction (the "tenancy step") and before the second one of the same request: the second
// transaction reads its own pair from set_context, so the cached allow of the first pair is not served.
func TestAuthzEpochIsReadPerTransaction(t *testing.T) {
	m := &Members{}
	d, a := &DB{Members: m, As: member}, &Authorizer{Members: m}
	first, second := canIn(t, d, a, "issue.update"), canIn(t, d, a, "issue.update")
	if !first || !second || a.Loads() != 1 {
		t.Fatalf("same pair must be served from cache (loads=%d)", a.Loads())
	}
	m.Revoke(ws, member.UserID, "issue.update")
	if canIn(t, d, a, "issue.update") || a.Loads() != 2 {
		t.Fatalf("revoked access served from a stale pair (loads=%d)", a.Loads())
	}
}

func TestAuthzSharedRolesEpochInvalidatesEveryMember(t *testing.T) {
	m := &Members{}
	d, a := &DB{Members: m, As: member}, &Authorizer{Members: m}
	canIn(t, d, a, "issue.read")
	m.BumpRoles(ws)
	canIn(t, d, a, "issue.read")
	if a.Loads() != 2 {
		t.Fatalf("a roles_epoch bump must miss the cache (loads=%d)", a.Loads())
	}
}

func TestAuthzOutsideTransactionFailsClosed(t *testing.T) {
	a := &Authorizer{Members: &Members{}}
	if _, err := a.Can(ctx, member, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrNoTxContext) {
		t.Fatalf("want ErrNoTxContext, got %v", err)
	}
	sys := reqctx.Actor{WorkspaceID: ws, ActorType: "system"}
	if d, err := a.Can(ctx, sys, "issue.read", authz.Scope{}); err != nil || !d.Allow {
		t.Fatal("system actors run without a membership pair")
	}
}

func TestAuthzOtherMemberUsesItsOwnPairInTheSameTransaction(t *testing.T) {
	m := &Members{}
	other := reqctx.Actor{WorkspaceID: ws, UserID: uuid.New()}
	d, a := &DB{Members: m, As: member}, &Authorizer{Members: m}
	_ = d.WithTx(ctx, db.TxOptions{}, func(c context.Context, _ db.Tx) error {
		_, _ = a.Explain(c, other, "issue.read", authz.Scope{})
		m.Revoke(ws, other.UserID, "issue.read")
		x, _ := a.Explain(c, other, "issue.read", authz.Scope{})
		if x.Decision.Allow {
			t.Error("target's own pair must be read, not the caller's")
		}
		return nil
	})
}
