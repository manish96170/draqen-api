package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestIsolationAndAccessMode(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModePG, ProfileAPI, app, nil)
	ctx := actorCtx(uuid.New(), uuid.New())
	_ = d.WithTx(ctx, TxOptions{}, noop)
	_ = d.WithTx(ctx, TxOptions{ReadOnly: true, Isolation: pgx.Serializable}, noop)
	if app.opts[0].IsoLevel != pgx.ReadCommitted || app.opts[0].AccessMode != pgx.ReadWrite {
		t.Fatalf("%+v", app.opts[0])
	}
	if app.opts[1].IsoLevel != pgx.Serializable || app.opts[1].AccessMode != pgx.ReadOnly {
		t.Fatalf("%+v", app.opts[1])
	}
	if err := d.WithTx(ctx, TxOptions{Isolation: "x; drop table t"}, noop); !errors.Is(err, errIsolation) {
		t.Fatal(err)
	}
}

func TestPanicRollsBackAndRepanics(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	hook := false
	func() {
		defer func() {
			if r := recover(); r != "kaboom" {
				t.Fatalf("re-panic expected, got %v", r)
			}
		}()
		_ = d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{}, func(c context.Context, tx Tx) error {
			tx.OnCommit(func(context.Context) { hook = true })
			panic("kaboom")
		})
	}()
	if app.rollbacks != 1 || app.committed != 0 || hook {
		t.Fatalf("rollbacks=%d committed=%d hook=%v", app.rollbacks, app.committed, hook)
	}
}

func TestErrorRollsBackAndSkipsHooks(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	hook := false
	err := d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{}, func(c context.Context, tx Tx) error {
		tx.OnCommit(func(context.Context) { hook = true })
		return errBoom
	})
	if !errors.Is(err, errBoom) || app.rollbacks != 1 || hook {
		t.Fatalf("%v %d %v", err, app.rollbacks, hook)
	}
}

func TestHooksRunAfterCommitInOrderAndSurviveAPanic(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var order []string
	err := d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{}, func(c context.Context, tx Tx) error {
		tx.OnCommit(func(context.Context) { order = append(order, "a:"+app.log[len(app.log)-1]) })
		tx.OnCommit(func(context.Context) { panic("hook") })
		tx.OnCommit(func(context.Context) { order = append(order, "c") })
		if tx.Raw() == nil {
			t.Error("Raw must expose the pgx tx")
		}
		return nil
	})
	if err != nil || strings.Join(order, ",") != "a:commit,c" {
		t.Fatalf("%v %v", err, order)
	}
}
