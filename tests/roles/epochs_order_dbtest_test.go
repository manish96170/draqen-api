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
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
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
	return db.WithTxInfo(context.Background(), db.TxInfo{Workspace: ws, Q: tx})
}

// M05: callers that bump in several steps cannot deadlock each other: the second step of the one that goes against the order is refused, not run.
func TestSeparateBumpCallsInOppositeOrderCannotDeadlock(t *testing.T) {
	e := setup(t)
	a, b := openPair(t, e)
	c1, c2 := txCtxOf(a, wsA), txCtxOf(b, wsA)
	if err := authzepoch.BumpSubjects(c1, wsA, userU); err != nil {
		t.Fatal(err)
	}
	if err := authzepoch.BumpSubjects(c2, wsA, userV); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	go func() { errs <- authzepoch.BumpSubjects(c1, wsA, userV) }() // ascending: waits for tx 2
	time.Sleep(300 * time.Millisecond)
	if err := authzepoch.BumpSubjects(c2, wsA, userU); !errors.Is(err, authzepoch.ErrOutOfOrder) {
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
			if err := authzepoch.BumpSubjects(ctx, wsA, userU); err != nil {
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
	if err := authzepoch.BumpRoles(txCtxOf(a, wsA), wsA); err != nil {
		t.Fatal(err)
	}
	_ = a.Rollback(context.Background())
	_ = b.Commit(context.Background())
	if got := pair(t, e.conn(t, "draqen_worker", "draqen"), wsA, userU); got.Roles != 0 {
		t.Fatalf("a bump made on a rolled-back transaction moved the epoch: %+v", got)
	}
}

// M06: the nil subject is the workspace row, never a member.
func TestNilSubjectHasNoMemberEpoch(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	bump(t, app, wsA, authzepoch.Change{Roles: true})
	inTx(t, app, wsA, func(ctx context.Context, tx pgx.Tx) {
		got, err := authzepoch.Read(ctx, wsA, uuid.Nil)
		if err != nil || got != (reqctx.Epochs{Roles: 1}) {
			t.Errorf("Read(nil user) = %+v %v, want only the workspace epoch", got, err)
		}
	})
	if got := pair(t, app, wsA, uuid.Nil); got != (reqctx.Epochs{Roles: 1}) {
		t.Errorf("set_context with the nil uuid as user = %+v, want only the workspace epoch", got)
	}
	if err := authzepoch.BumpSubjects(txCtxOf(app2(t, e), wsA), wsA, uuid.Nil); !errors.Is(err, authzepoch.ErrNilID) {
		t.Errorf("bump of the nil subject: %v", err)
	}
}

func app2(t *testing.T, e *env) pgx.Tx {
	a, _ := openPair(t, e)
	return a
}

// M07: a forged context reaches the rows of another workspace (ws_isolation follows the forgeable GUC, as on every tenant table), but only as far as a
// bump: it cannot jump an epoch, push it to the bigint limit, lower it or start a row above 1.
func TestForgedContextCanOnlyBumpByOne(t *testing.T) {
	e := setup(t)
	app := e.conn(t, "draqen_app", "draqen")
	bump(t, app, wsB, authzepoch.Change{Roles: true, Subjects: []uuid.UUID{userU}})
	ctx := context.Background()
	if _, err := app.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, wsB.String()); err != nil {
		t.Fatal(err)
	}
	defer resetGUC(t, app)
	for name, q := range map[string]string{
		"overflow":     `UPDATE authz_epochs SET authz_epoch = 9223372036854775807`,
		"jump":         `UPDATE authz_epochs SET authz_epoch = authz_epoch + 2`,
		"lower":        `UPDATE authz_epochs SET authz_epoch = authz_epoch - 1`,
		"step to max":  `UPDATE authz_epochs SET authz_epoch = authz_epoch + 9223372036854775000`,
		"insert above": `INSERT INTO authz_epochs (workspace_id, subject_id, authz_epoch) VALUES ('` + wsB.String() + `', gen_random_uuid(), 500)`,
	} {
		_, err := app.Exec(ctx, q)
		var pe *pgconn.PgError
		if name == "insert above" {
			var got int64
			if err != nil || app.QueryRow(ctx, `SELECT max(authz_epoch) FROM authz_epochs WHERE authz_epoch >= 500`).Scan(&got) == nil && got != 0 {
				t.Errorf("%s: a new row must start at 1: %v %d", name, err, got)
			}
			continue
		}
		if !errors.As(err, &pe) || pe.Code != "23514" && pe.Code != "22003" {
			t.Errorf("%s: want a refusal, got %v", name, err)
		}
	}
	if tag, err := app.Exec(ctx, `UPDATE authz_epochs SET authz_epoch = authz_epoch + 1`); err != nil || tag.RowsAffected() < 2 {
		t.Errorf("a bump by one must still work: %v", err)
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
				err := authzepoch.BumpSubjects(db.WithTxInfo(ctx, db.TxInfo{Workspace: wsA, Q: tx}), wsA, in...)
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
