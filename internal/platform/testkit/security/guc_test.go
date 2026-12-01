//go:build dbtest

package security

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// syncInsert is the app path of the sync id (the app role holds no INSERT privilege on workspace_sync).
var syncInsert = stmt{sql: `SELECT ops.next_sync_id(1)`, fixed: true}

func guc(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (string, error) {
	var v *string
	err := q.QueryRow(ctx, `SELECT current_setting('app.workspace_id', true)`).Scan(&v)
	if v == nil {
		return "", err
	}
	return *v, err
}

// rawPool is a plain pool of ONE connection with no reset hook, so every check proves the transaction scoping itself, not the pool cleanup.
func rawPool(t *testing.T, d *testkit.TestDB) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(d.DSN())
	if err != nil {
		t.Fatal("dsn")
	}
	cfg.MaxConns = 1
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal("pool")
	}
	t.Cleanup(p.Close)
	return p
}

func TestGUCDoesNotLeakBetweenTransactionsOnOneConnection(t *testing.T) {
	d, e := newEnv(t, testkit.Options{})
	if err := seedStmt(context.Background(), e, syncInsert, wsA); err != nil {
		t.Fatal(state(err))
	}
	p := rawPool(t, d)
	e1 := env{pool: p}
	for _, commit := range []bool{true, false} {
		if err := inTx(p, wsA, commit, func(ctx context.Context, tx pgx.Tx) error { return nil }); err != nil {
			t.Fatal(state(err))
		}
		ctx := context.Background()
		if v, err := guc(ctx, p); err != nil || v != "" {
			t.Fatalf("after commit=%v the next transaction on the same connection sees app.workspace_id=%q (%v)", commit, v, err)
		}
		if n, err := count(e1, none, `SELECT count(*) FROM public.workspace_sync`); err != nil || n != 0 {
			t.Fatalf("after commit=%v a context-less transaction on the same connection reads %d rows (%v)", commit, n, err)
		}
	}
	// an error inside the transaction rolls the local setting back as well
	_ = inTx(p, wsA, false, func(ctx context.Context, tx pgx.Tx) error { _, err := tx.Exec(ctx, `SELECT 1/0`); return err })
	if v, _ := guc(context.Background(), p); v != "" {
		t.Fatalf("an aborted transaction leaked app.workspace_id=%q", v)
	}
}

// TestPoolReuseResetsSessionState: a session-level GUC set by one borrower is gone for the next borrower of the same connection.
func TestPoolReuseResetsSessionState(t *testing.T) {
	d := testkit.NewDB(t)
	ctx := context.Background()
	for round := 0; round < 3; round++ {
		var held []*pgxpool.Conn
		for i := 0; i < 8; i++ {
			c, err := d.Pool().Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := c.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, wsA); err != nil {
				t.Fatal(err)
			}
			held = append(held, c)
		}
		for _, c := range held {
			c.Release()
		}
		for i := 0; i < 8; i++ {
			c, err := d.Pool().Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if v, err := guc(ctx, c); err != nil || v != "" {
				t.Fatalf("round %d: a reused connection still carries app.workspace_id=%q (%v)", round, v, err)
			}
			held[i] = c
		}
		for _, c := range held {
			c.Release()
		}
	}
}

// TestConcurrentTenantsNeverSeeEachOther: many goroutines alternate tenants over the shared pool; every read is exactly its own tenant's.
func TestConcurrentTenantsNeverSeeEachOther(t *testing.T) {
	_, e := newEnv(t, testkit.Options{})
	for _, ws := range []string{wsA, wsB} {
		if err := seedStmt(context.Background(), e, syncInsert, ws); err != nil {
			t.Fatal(state(err))
		}
	}
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				own, other := wsA, wsB
				if (g+i)%2 == 1 {
					own, other = wsB, wsA
				}
				var got string
				err := inTx(e.pool, own, false, func(ctx context.Context, tx pgx.Tx) error {
					return tx.QueryRow(ctx, `SELECT string_agg(workspace_id::text, ',') FROM public.workspace_sync`).Scan(&got)
				})
				if err != nil || got != own {
					errs <- fmt.Sprintf("tenant %s read %q (%v), other %s", own, got, state(err), other)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for m := range errs {
		t.Error(m)
	}
}
