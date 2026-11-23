package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTransportRetriesWholeTxOnceBeforeCommit(t *testing.T) {
	for _, code := range []string{"08006", "08003", "57P01", "57P03", "53300"} {
		app := &fakePool{ctxErr: failFirst(1, pgErr(code))}
		d, _ := newImpl(ModeRDS, ProfileAPI, app, nil)
		var calls, hooks int
		if err := run(d, TxOptions{}, &calls, &hooks); err != nil || app.begins != 2 || hooks != 1 {
			t.Fatalf("%s: %v begins=%d", code, err, app.begins)
		}
	}
	app := &fakePool{ctxErr: failFirst(2, pgErr("08006"))}
	d, _ := newImpl(ModePG, ProfileAPI, app, nil)
	var calls, hooks int
	if err := run(d, TxOptions{}, &calls, &hooks); sqlState(err) != "08006" || app.begins != 2 {
		t.Fatalf("only ONE transparent retry: %v begins=%d", err, app.begins)
	}
}

func TestTransportErrorDuringCommitIsNeverRetried(t *testing.T) {
	app := &fakePool{commitErr: failFirst(1, pgErr("08006"))}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var calls, hooks int
	if err := run(d, TxOptions{}, &calls, &hooks); sqlState(err) != "08006" || calls != 1 || hooks != 0 {
		t.Fatalf("the outcome of a failed commit is unknown: %v calls=%d hooks=%d", err, calls, hooks)
	}
}

func TestPoolerErrorsRetryOnNeonOnly(t *testing.T) {
	for _, c := range []struct {
		mode  Mode
		retry bool
	}{{ModeNeon, true}, {ModeRDS, false}, {ModeRDSProxy, false}, {ModePG, false}} {
		for _, msg := range []string{"server closed the connection unexpectedly", "pgbouncer: query_wait_timeout"} {
			app := &fakePool{ctxErr: failFirst(1, errors.New(msg))}
			d, _ := newImpl(c.mode, ProfileAPI, app, nil)
			var calls, hooks int
			err := run(d, TxOptions{}, &calls, &hooks)
			if (err == nil) != c.retry {
				t.Errorf("%s %q: err=%v", c.mode, msg, err)
			}
		}
	}
}

func TestWakeRetryOnlyBeforeFirstStatement(t *testing.T) {
	app := &fakePool{beginErr: failFirst(2, &ConnectError{cause: pgErr("57P03")})}
	d, sleeps := newImpl(ModeNeon, ProfileAPI, app, nil)
	var calls, hooks int
	if err := run(d, TxOptions{}, &calls, &hooks); err != nil || d.wakeRetries.Load() != 2 {
		t.Fatalf("%v wake=%d", err, d.wakeRetries.Load())
	}
	if len(*sleeps) != 2 || (*sleeps)[0] != 200*time.Millisecond || (*sleeps)[1] != 400*time.Millisecond {
		t.Fatalf("200ms base, full jitter cap doubling: %v", *sleeps)
	}
	app = &fakePool{ctxErr: failFirst(1, pgErr("57P03"))}
	d, _ = newImpl(ModeNeon, ProfileAPI, app, nil)
	if err := run(d, TxOptions{}, &calls, &hooks); err != nil || d.wakeRetries.Load() != 0 {
		t.Fatalf("an error inside the transaction is a whole-tx retry, not a wake retry: %v", err)
	}
}

func TestWakeRetriesAreBoundedAndSkipAuthErrors(t *testing.T) {
	app := &fakePool{beginErr: failFirst(99, &ConnectError{cause: errors.New("dial")})}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var calls, hooks int
	var ce *ConnectError
	if err := run(d, TxOptions{}, &calls, &hooks); !errors.As(err, &ce) || app.begins != 4 {
		t.Fatalf("3 retries = 4 attempts: %v begins=%d", err, app.begins)
	}
	app = &fakePool{beginErr: failFirst(99, &ConnectError{cause: pgErr("28P01")})}
	d, _ = newImpl(ModeNeon, ProfileAPI, app, nil)
	_ = run(d, TxOptions{}, &calls, &hooks)
	if app.begins != 1 {
		t.Fatalf("a rejected password is not a wake: begins=%d", app.begins)
	}
}

func TestBackoffIsFullJitter(t *testing.T) {
	d := &impl{rnd: func() float64 { return 0 }}
	if d.backoff(200*time.Millisecond, 3) != 0 {
		t.Fatal("full jitter reaches 0")
	}
	d.rnd = func() float64 { return 0.5 }
	if d.backoff(200*time.Millisecond, 2) != 400*time.Millisecond {
		t.Fatal(d.backoff(200*time.Millisecond, 2))
	}
}

func TestCancelledContextStopsRetrying(t *testing.T) {
	ctx, cancel := context.WithCancel(actorCtx(uuid.New(), uuid.New()))
	app := &fakePool{ctxErr: func(int) error { cancel(); return pgErr("40001") }}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	err := d.WithTx(ctx, TxOptions{}, noop)
	if sqlState(err) != "40001" || app.begins != 1 {
		t.Fatalf("%v begins=%d", err, app.begins)
	}
}
