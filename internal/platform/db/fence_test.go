package db

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type testFence struct {
	err   error
	calls int
}

func (f *testFence) fence() TxFence {
	return func(context.Context, Tx) error { f.calls++; return f.err }
}

func TestTxFenceRunsBeforeCallbackAndAbortsIt(t *testing.T) {
	app := &fakePool{}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	f := &testFence{}
	ctx := WithTxFence(actorCtx(uuid.New(), uuid.New()), f.fence())
	ran := false
	if err := d.WithTx(ctx, TxOptions{}, func(context.Context, Tx) error { ran = f.calls == 1; return nil }); err != nil || !ran {
		t.Fatalf("fence must run once before the callback: %v ran=%v", err, ran)
	}
	lost := errors.New("lost")
	f.err, ran = lost, false
	err := d.WithTx(ctx, TxOptions{}, func(context.Context, Tx) error { ran = true; return nil })
	if !errors.Is(err, lost) || ran {
		t.Fatalf("a failing fence aborts the transaction before the callback: %v ran=%v", err, ran)
	}
	n := f.calls
	_ = d.WithTx(WithoutTxFence(ctx), TxOptions{}, noop)
	_ = d.WithTx(ctx, TxOptions{ReadOnly: true}, noop)
	if f.calls != n {
		t.Fatal("WithoutTxFence and read-only transactions skip the fence")
	}
}
