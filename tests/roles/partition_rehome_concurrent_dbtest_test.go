//go:build dbtest

package roles

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestU67RehomeWithConcurrentInserts: writers that insert while the move runs queue behind its table lock and lose nothing. Their rows are in the
// DEFAULT partition (before the lock) or in the new partitions (after it); at the end the default is empty and every acknowledged row is there.
func TestU67RehomeWithConcurrentInserts(t *testing.T) {
	e := setup(t)
	u67Run(t, e, u67Now)
	ctx := context.Background()
	for i := range 200 {
		if err := u67Insert(e, t, time.Date(2030, 1, 1, 0, 0, i, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	w, err := pgx.Connect(ctx, e.dsn("postgres", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close(ctx)
	var wg sync.WaitGroup
	done, okN := make(chan struct{}), new(int64)
	wg.Add(1)
	go func() {
		defer wg.Done()
		u67Writer(ctx, t, w, done, okN)
	}()
	time.Sleep(200 * time.Millisecond)
	res, rerr := u67Creator(e, t, "draqen_migrate", u67Now).Rehome(ctx, "outbox")
	time.Sleep(200 * time.Millisecond)
	close(done)
	wg.Wait()
	if rerr != nil {
		t.Fatalf("rehome: %v", rerr)
	}
	n, _ := u67Print(t, e)
	if n != 200+*okN {
		t.Fatalf("rows = %d, want %d (200 + %d acknowledged): rows were lost", n, 200+*okN, *okN)
	}
	if res.Moved < 200 {
		t.Fatalf("moved %d, want at least the 200 that were there", res.Moved)
	}
	var left int64
	if err := w.QueryRow(ctx, `SELECT count(*) FROM outbox_default`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("default holds %d rows after the move: %v", left, err)
	}
	if rows, state := u67Gate(t, e, "outbox"); rows != 0 || state != "open" {
		t.Fatalf("gate = %d %s", rows, state)
	}
}

// u67Writer inserts until done is closed, alternately into the DEFAULT range and an existing partition; an insert may wait for the move, never fail.
func u67Writer(ctx context.Context, t *testing.T, w *pgx.Conn, done <-chan struct{}, okN *int64) {
	for i := 0; ; i++ {
		select {
		case <-done:
			return
		default:
		}
		at := time.Date(2030, 1, 1, 1, 0, 0, i, time.UTC)
		if i%2 == 1 {
			at = time.Date(2026, 12, 20, 1, 0, 0, i, time.UTC)
		}
		if _, err := w.Exec(ctx, u67Outbox, at); err != nil {
			t.Errorf("a concurrent insert failed: %v", err)
			return
		}
		*okN++
	}
}
