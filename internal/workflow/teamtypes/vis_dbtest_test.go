//go:build dbtest

package teamtypes_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

func TestVisibilityAgainstRealTablesAndEngine(t *testing.T) {
	r := newRig(t)
	em := &recEmit{}
	v, err := teamtypes.NewVisibility(&fakeAuthz{}, teamtypes.PgVisStore{}, em, teamtypes.PgBumper{})
	if err != nil {
		t.Fatal(err)
	}
	team, st := id("db:t"), id("db:s1b")
	cust := teamtypes.HiddenFor{SubjectType: "member_type", MemberType: "customer"}
	role := id("db:r")
	err = r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		got, err := v.Replace(ctx, tx, r.actor("internal"), team, st, []teamtypes.HiddenFor{cust, {SubjectType: "role", RoleID: &role}})
		if err == nil && len(got.HiddenFor) != 2 {
			t.Errorf("put %+v", got)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.epoch(t) != 2 || len(em.types) != 1 {
		t.Fatalf("epoch %d events %v", r.epoch(t), em.types)
	}
	err = r.tx(t, true, func(ctx context.Context, tx db.Tx) error {
		got, err := v.Read(ctx, tx, r.actor("internal"), team, st)
		if err != nil || len(got.HiddenFor) != 2 {
			t.Errorf("get %+v %v", got, err)
		}
		_, err = v.Read(ctx, tx, r.actor("customer"), team, st)
		if c, _ := code(err); c != apperr.CodeNotFound {
			t.Errorf("customer read: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Replace is a full replace: an empty set shows the status to everyone again.
	_ = r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		got, err := v.Replace(ctx, tx, r.actor("internal"), team, st, []teamtypes.HiddenFor{})
		if err != nil || len(got.HiddenFor) != 0 {
			t.Errorf("clear %+v %v", got, err)
		}
		return err
	})
	err = r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		_, err := v.Replace(ctx, tx, r.actor("internal"), team, id("db:nope"), nil)
		return err
	})
	if c, _ := code(err); c != apperr.CodeNotFound {
		t.Fatalf("unknown status: %v", err)
	}
}

type nopMatcher struct{}

func (nopMatcher) Match(context.Context, json.RawMessage, any) (bool, error) { return true, nil }

type nopPolicy struct{}

func (nopPolicy) CanOverride(context.Context, db.Querier, reqctx.Actor, uuid.UUID) (bool, error) {
	return false, nil
}

func (nopPolicy) CanBypass(context.Context, db.Querier, reqctx.Actor, uuid.UUID) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}

// Hidden statuses are omitted per caller by the engine over the rows this unit writes: the customer row hides the status for a customer
// and not for an internal member, and a second write (new epoch) is seen at once.
func TestHiddenStatusIDsOverWrittenRows(t *testing.T) {
	r := newRig(t)
	v, _ := teamtypes.NewVisibility(&fakeAuthz{}, teamtypes.PgVisStore{}, &recEmit{}, teamtypes.PgBumper{})
	team, st := id("db:t"), id("db:s1b")
	write := func(rows ...teamtypes.HiddenFor) {
		if err := r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
			_, err := v.Replace(ctx, tx, r.actor("internal"), team, st, rows)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	ev, err := gates.NewEvaluator(gates.Launch(gates.Deps{}), gates.PgLoader{}, nopMatcher{}, nopPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	hold, err := engine.NewPgHoldings(func(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) { return false, nil })
	if err != nil {
		t.Fatal(err)
	}
	eng, err := engine.New(engine.Deps{Repo: engine.PgRepo{}, Epochs: engine.PgRepo{}, Mode: fixedMode{}, Holdings: hold, Gates: ev})
	if err != nil {
		t.Fatal(err)
	}
	hidden := func(mt reqctx.MemberType) (n int) {
		_ = r.tx(t, true, func(ctx context.Context, tx db.Tx) error {
			a := r.actor(mt)
			m, err := eng.HiddenStatusIDs(ctx, tx, a, team)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := m[st]; ok {
				n = 1
			}
			return nil
		})
		return n
	}
	write(teamtypes.HiddenFor{SubjectType: "member_type", MemberType: "customer"})
	if hidden("customer") != 1 || hidden("internal") != 0 {
		t.Fatal("the status must be hidden from a customer and visible to an internal member")
	}
	write()
	if hidden("customer") != 0 {
		t.Fatal("clearing the rows must show the status again (the epoch bump drops the engine cache)")
	}
}
