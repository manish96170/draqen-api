package db

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

var (
	_ DB     = (*impl)(nil)
	_ DB     = (*routed)(nil)
	_ Tx     = (*txn)(nil)
	_ Prober = probe{}
	_ Prober = routedProbe{}
)

func TestReadIsReadOnlyWithGUCsAndNoEscapeHatch(t *testing.T) {
	app := &fakePool{roles: 4, subject: 9}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var ti TxInfo
	err := d.Read(actorCtx(uuid.New(), uuid.New()), func(c context.Context, q Querier) error {
		ti, _ = TxInfoFrom(c)
		if _, ok := q.(Tx); ok {
			t.Error("a Read callback must not be able to reach Raw or OnCommit")
		}
		return nil
	})
	if err != nil || app.opts[0].AccessMode != pgx.ReadOnly || app.txs[0].stmts[0].sql != setContextSQL {
		t.Fatalf("%v %+v", err, app.opts)
	}
	if ti.Epochs != (reqctx.Epochs{Roles: 4, Subject: 9}) {
		t.Fatalf("Read reads its own epoch pair: %+v", ti)
	}
}

func TestReadDoesNotRetrySerialization(t *testing.T) {
	app := &fakePool{ctxErr: failFirst(9, pgErr("40001"))}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	if err := d.Read(actorCtx(uuid.New(), uuid.New()), func(context.Context, Querier) error { return nil }); sqlState(err) != "40001" || app.begins != 1 {
		t.Fatalf("%v begins=%d", err, app.begins)
	}
}

func TestEveryAttemptReadsItsOwnEpochPairAndStartsWithoutHooks(t *testing.T) {
	app := &fakePool{roles: 1, subject: 1}
	app.ctxErr = func(n int) error {
		if n == 0 {
			app.roles, app.subject = 2, 5
			return pgErr("40001")
		}
		return nil
	}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var seen []reqctx.Epochs
	err := d.WithTx(actorCtx(uuid.New(), uuid.New()), TxOptions{}, func(c context.Context, _ Tx) error {
		ti, _ := TxInfoFrom(c)
		seen = append(seen, ti.Epochs)
		return nil
	})
	if err != nil || len(seen) != 1 || seen[0] != (reqctx.Epochs{Roles: 2, Subject: 5}) {
		t.Fatalf("a revocation committed between attempts is seen by the retry: %v %v", err, seen)
	}
	ti, ok := TxInfoFrom(context.Background())
	if ok || ti.Q != nil {
		t.Fatal("TxInfo must not exist outside a callback")
	}
}

func TestConcurrentTransactionsDoNotShareState(t *testing.T) {
	// The attempt number is global, so which transaction meets a failure depends on scheduling. Bound the injected failures and give the retry budget
	// the same bound: no schedule can exhaust it, and every transaction still has to commit.
	const failures = 30
	app := &fakePool{ctxErr: func(n int) error {
		if n < failures && n%3 == 0 {
			return pgErr("40001")
		}
		return nil
	}}
	d, _ := newImpl(ModeNeon, ProfileAPI, app, nil)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ws := uuid.New()
			err := d.WithTx(actorCtx(ws, uuid.New()), TxOptions{Retry: failures}, func(c context.Context, tx Tx) error {
				if ti, _ := TxInfoFrom(c); ti.Workspace != ws {
					t.Error("TxInfo of another transaction")
				}
				tx.OnCommit(func(context.Context) {})
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if app.committed != 40 {
		t.Fatalf("committed %d", app.committed)
	}
}
