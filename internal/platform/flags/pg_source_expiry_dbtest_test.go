//go:build dbtest

package flags_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/flags"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const past = "'2020-01-01 00:00:00+00'"

func TestExpiredRowsKeepTheirLastValue(t *testing.T) {
	s, d, _ := newSource(t)
	w := "'" + wsA.String() + "'"
	seed(t, d, row("e.inst", "NULL", true, 100, `{"n":1}`, past)+";"+row("e.off", "NULL", false, 100, "{}", past)+";"+
		row("e.both", "NULL", false, 100, "{}", "NULL")+";"+row("e.both", w, true, 100, `{"n":2}`, past))
	rows, err := s.Load(bg, wsA)
	if err != nil || len(rows) != 3 {
		t.Fatalf("expired rows are returned: %v %+v", err, rows)
	}
	got := byKey(rows)
	if in := got["e.inst"]; !in.Enabled || in.Workspace != uuid.Nil || in.ExpiresAt == nil || !in.ExpiresAt.Before(clock.System().Now()) {
		t.Fatalf("expired instance default: %+v", in)
	}
	if b := got["e.both"]; !b.Enabled || b.Workspace != wsA || b.ExpiresAt == nil {
		t.Fatalf("expired workspace override: %+v", b)
	}
	e, err := flags.New(flags.Deps{Source: s, Clock: clock.System()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: wsA, UserID: uuid.New()})
	var v struct{ N int }
	if !e.Enabled(ctx, "e.inst") || e.Enabled(ctx, "e.off") || !e.Enabled(ctx, "e.both") {
		t.Fatal("an expired flag evaluates to its last value")
	}
	if found, err := e.Variant(ctx, "e.both", &v); !found || err != nil || v.N != 2 {
		t.Fatalf("expired override payload: %v %v %+v", found, err, v)
	}
}

func TestNilWorkspaceInAWorkspaceContextFailsClosed(t *testing.T) {
	s, d, _ := newSource(t)
	seed(t, d, row("o.k", "NULL", false, 100, "{}", "NULL")+";"+row("o.k", "'"+wsA.String()+"'", true, 100, "{}", "NULL"))
	ctx := reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: wsA, UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	if rows, err := s.Load(ctx, uuid.Nil); !errors.Is(err, flags.ErrWorkspaceActor) || rows != nil {
		t.Fatalf("an override must never be labelled an instance default: %v %+v", rows, err)
	}
	user := reqctx.WithActor(bg, reqctx.Actor{UserID: uuid.New(), MemberType: "internal", ActorType: "user"})
	if rows, err := s.Load(user, uuid.Nil); err != nil || len(rows) != 1 || rows[0].Enabled || rows[0].Workspace != uuid.Nil {
		t.Fatalf("a user-only actor reads the defaults: %v %+v", err, rows)
	}
}
