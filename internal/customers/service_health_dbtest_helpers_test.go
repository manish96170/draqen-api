//go:build dbtest

package customers_test

import (
	"errors"
	"testing"
	"time"
)

func asAppErr[T any](err error, out *T) bool { return errors.As(err, out) }

func isErr(err, target error) bool { return errors.Is(err, target) }

// waitAdvisoryWaiter polls pg_locks (bounded) until a backend of this database waits for an advisory lock: the barrier of the race, no sleeps of fixed length.
func waitAdvisoryWaiter(t *testing.T, r *rig) {
	t.Helper()
	cn := r.ownerConn(t)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := cn.QueryRow(bg, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no waiter on the health config lock")
}
