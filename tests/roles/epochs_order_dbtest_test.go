//go:build dbtest

package roles

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/authzepoch"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func openPair(t *testing.T, e *env) (a, b pgx.Tx) {
	t.Helper()
	ctx := context.Background()
	other, err := pgx.Connect(ctx, e.dsn("draqen_app", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close(ctx) })
	a, _ = e.conn(t, "draqen_app", "draqen").Begin(ctx)
	b, _ = other.Begin(ctx)
	for _, tx := range []pgx.Tx{a, b} {
		t.Cleanup(func() { _ = tx.Rollback(ctx) })
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, $2, 'internal', 'user')`, wsA, userU); err != nil {
			t.Fatal(err)
		}
	}
	return a, b
}

func txCtxOf(tx pgx.Tx, ws uuid.UUID) context.Context {
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: db.QuerierOfTx(tx)})
}

// M05: callers that bump in several steps cannot deadlock each other: the second step of the one that goes against the order is refused, not run.
func TestSeparateBumpCallsInOppositeOrderCannotDeadlock(t *testing.T) {
	e := setup(t)
	a, b := openPair(t, e)
	c1, c2 := txCtxOf(a, wsA), txCtxOf(b, wsA)
	if err := authzepoch.BumpSubjects(c1, a, wsA, userU); err != nil {
		t.Fatal(err)
	}
	if err := authzepoch.BumpSubjects(c2, b, wsA, userV); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	go func() { errs <- authzepoch.BumpSubjects(c1, a, wsA, userV) }() // ascending: waits for tx 2
	time.Sleep(300 * time.Millisecond)
	if err := authzepoch.BumpSubjects(c2, b, wsA, userU); !errors.Is(err, authzepoch.ErrOutOfOrder) {
		t.Fatalf("the opposite order must be refused before it runs: %v", err)
	}
	_ = b.Rollback(context.Background())
	if err := <-errs; err != nil {
		t.Fatalf("the ascending caller must proceed once the other gave up: %v", err)
	}
}

// M05: one member in two calls of one transaction is bumped once.
func TestMemberBumpedOnceAcrossCalls(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	inTx(t, app, wsA, func(ctx context.Context, tx pgx.Tx) {
		for i := 0; i < 2; i++ {
			if err := authzepoch.BumpSubjects(ctx, tx, wsA, userU); err != nil {
				t.Fatal(err)
			}
		}
	})
	if got := pair(t, app, wsA, userU); got.Subject != 1 {
		t.Fatalf("member epoch %d after two calls in one transaction, want 1", got.Subject)
	}
}

// M04: the bump belongs to the transaction of the ctx; the epoch moves only when that transaction commits.
func TestBumpFollowsTheTransactionOfTheContext(t *testing.T) {
	e := setup(t)
	a, b := openPair(t, e)
	if err := authzepoch.BumpRoles(txCtxOf(a, wsA), a, wsA); err != nil {
		t.Fatal(err)
	}
	_ = a.Rollback(context.Background())
	_ = b.Commit(context.Background())
	if got := pair(t, e.conn(t, "draqen_worker", "draqen"), wsA, userU); got.Roles != 0 {
		t.Fatalf("a bump made on a rolled-back transaction moved the epoch: %+v", got)
	}
}

// Opposite caller orders over the same members, each in one call, never deadlock: the bump sorts and the statement locks in that order (ci: lock order, step 7).
func TestOverlappingMemberBumpsDoNotDeadlock(t *testing.T) {
	e := setup(t)
	users := make([]uuid.UUID, 60)
	for i := range users {
		users[i] = uuid.New()
	}
	var dead, fail atomic.Int32
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			c, err := pgx.Connect(context.Background(), e.dsn("draqen_app", "draqen"))
			if err != nil {
				fail.Add(1)
				return
			}
			defer func() { _ = c.Close(context.Background()) }()
			for r := 0; r < 40; r++ {
				in := append([]uuid.UUID(nil), users...)
				if (g+r)%2 == 1 {
					for i, j := 0, len(in)-1; i < j; i, j = i+1, j-1 {
						in[i], in[j] = in[j], in[i]
					}
				}
				ctx := context.Background()
				tx, _ := c.Begin(ctx)
				_, _ = tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA)
				err := authzepoch.BumpSubjects(db.WithTxInfo(ctx, db.TxInfo{Workspace: wsA, Q: db.QuerierOfTx(tx)}), tx, wsA, in...)
				var pe *pgconn.PgError
				if errors.As(err, &pe) && pe.Code == "40P01" {
					dead.Add(1)
				} else if err != nil {
					fail.Add(1)
				}
				_ = tx.Commit(ctx)
			}
		}(g)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Minute):
		t.Fatal("bumps did not finish")
	}
	if dead.Load() != 0 || fail.Load() != 0 {
		t.Fatalf("%d deadlocks, %d other failures among 320 overlapping bump transactions", dead.Load(), fail.Load())
	}
}
