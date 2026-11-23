package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

func failFirst(n int, err error) func(int) error {
	return func(i int) error {
		if i < n {
			return err
		}
		return nil
	}
}

func run(d *impl, o TxOptions, calls *int, hooks *int) error {
	return d.WithTx(actorCtx(uuid.New(), uuid.New()), o, func(c context.Context, tx Tx) error {
		*calls++
		tx.OnCommit(func(context.Context) { *hooks++ })
		return nil
	})
}

func TestSerializationRetriesTwiceThenSucceeds(t *testing.T) {
	for _, code := range []string{"40001", "40P01"} {
		app := &fakePool{ctxErr: failFirst(2, pgErr(code))}
		d, sleeps := newImpl(ModeNeon, ProfileAPI, app, nil)
		var calls, hooks int
		if err := run(d, TxOptions{}, &calls, &hooks); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		if app.begins != 3 || app.rollbacks != 2 || app.committed != 1 || hooks != 1 {
			t.Fatalf("%s: begins=%d rollbacks=%d committed=%d hooks=%d", code, app.begins, app.rollbacks, app.committed, hooks)
		}
		if len(*sleeps) != 2 || (*sleeps)[0] != 40*time.Millisecond || (*sleeps)[1] != 80*time.Millisecond {
			t.Fatalf("jittered 20ms*2^attempt expected: %v", *sleeps)
		}
	}
}

func TestSerializationInCallbackAndAtCommitRetry(t *testing.T) {
	app := &fakePool{commitErr: failFirst(1, pgErr("40001"))}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var calls, hooks int
	if err := run(d, TxOptions{}, &calls, &hooks); err != nil || calls != 2 || hooks != 1 {
		t.Fatalf("%v calls=%d hooks=%d", err, calls, hooks)
	}
	calls = 0
	err := d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{}, func(context.Context, Tx) error {
		calls++
		return fmt.Errorf("wrapped: %w", pgErr("40P01"))
	})
	if sqlState(err) != "40P01" || calls != 3 {
		t.Fatalf("budget of 2 retries = 3 runs: %v calls=%d", err, calls)
	}
}

func TestRetryBudgetMatrix(t *testing.T) {
	cases := []struct {
		name string
		o    TxOptions
		want int
	}{
		{"default read-write", TxOptions{}, 2}, {"explicit", TxOptions{Retry: 5}, 5}, {"disabled", TxOptions{Retry: -1}, 0},
		{"system default", TxOptions{System: true}, 0}, {"read-only default", TxOptions{ReadOnly: true}, 0},
		{"system explicit", TxOptions{System: true, Retry: 1}, 1},
	}
	for _, c := range cases {
		if got := retryBudget(c.o); got != c.want {
			t.Errorf("%s: %d want %d", c.name, got, c.want)
		}
	}
	app := &fakePool{ctxErr: failFirst(9, pgErr("40001"))}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var calls, hooks int
	_ = run(d, TxOptions{Retry: -1}, &calls, &hooks)
	if calls != 0 || app.begins != 1 {
		t.Fatalf("Retry<0 must not retry: begins=%d", app.begins)
	}
}

func TestOtherErrorsAreNotRetried(t *testing.T) {
	app := &fakePool{ctxErr: failFirst(9, pgErr("23505"))}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var calls, hooks int
	if err := run(d, TxOptions{}, &calls, &hooks); sqlState(err) != "23505" || app.begins != 1 {
		t.Fatalf("%v begins=%d", err, app.begins)
	}
}
