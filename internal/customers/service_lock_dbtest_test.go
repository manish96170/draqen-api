//go:build dbtest

package customers_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/customers"
)

// lockRig holds a connection that locks a row and a probe that observes pg_locks. mine are the pids of the test's own connections and db the oid of THIS

// test's database, so another test or backend never counts.

type lockRig struct {
	r      *rig
	holder *pgx.Conn
	probe  *pgx.Conn
	mine   []int
	db     uint32
}

func newLockRig(t *testing.T, tag string) *lockRig {
	return newLockRigWith(t, newRig(t, tag, people))
}

func newLockRigWith(t *testing.T, r *rig) *lockRig {
	l := &lockRig{r: r, holder: r.tdb.OwnerConn(t), probe: r.tdb.OwnerConn(t)}
	for _, c := range []*pgx.Conn{l.holder, l.probe} {
		if _, err := c.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, r.ws.String()); err != nil {
			t.Fatal(err)
		}
		var pid int
		if err := c.QueryRow(bg, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		l.mine = append(l.mine, pid)
	}
	if err := l.probe.QueryRow(bg, `SELECT oid FROM pg_database WHERE datname = current_database()`).Scan(&l.db); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *lockRig) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	if _, err := l.holder.Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
}

// waiters blocks until n backends of THIS test's database wait for a lock (not granted), excluding the test's own connections by pid. The poll has

// a 20 s deadline and no sleep: the probe query is the only pacing.

func (l *lockRig) waiters(t *testing.T, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	for {
		var got int
		if err := l.probe.QueryRow(ctx, `SELECT count(DISTINCT w.pid) FROM pg_locks w
WHERE w.locktype IN ('transactionid', 'tuple', 'advisory') AND NOT w.granted AND w.pid <> ALL($2)
  AND EXISTS (SELECT 1 FROM pg_locks r WHERE r.pid = w.pid AND r.locktype = 'relation' AND r.database = $1)`, l.db, l.mine).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got >= n {
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("only %d backends wait, want %d", got, n)
		}
	}
}

// Two updaters with the same expected_version: exactly one wins, the other gets the 409. A test connection holds the row lock; both updaters are seen

// waiting in pg_locks; the lock is released and they run one after the other.

func TestTwoUpdatersWithTheSameVersionExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "race")
	r := l.r
	c := r.create(t, "admin", customers.CreateInput{Name: "Race"})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, c.ID())
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.svc.Update(deadline(t, r), r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), ExpectedVersion: ptr(1), WebsiteURL: customers.Some(ptr(fmt.Sprintf("https://by-%d.example.test", i)))})
			errs <- err
		}()
	}
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	close(errs)
	won, lost := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			won++
		case code(err) == "conflict":
			lost++
		default:
			t.Fatalf("unexpected: %v", err)
		}
	}
	if won != 1 || lost != 1 {
		t.Fatalf("won %d, lost %d: exactly one updater must win", won, lost)
	}
	if n := r.ownerInt(t, `SELECT version FROM customers WHERE id = $1`, c.ID()); n != 2 {
		t.Fatalf("version %d, want 2", n)
	}
}

// Two creators of the same name: the advisory lock serializes them, exactly one row exists and the loser gets customer_name_taken (not a 500 from the

// unique index).

// RULE-6 under concurrency: with room for one more customer, two concurrent creates admit exactly one.
