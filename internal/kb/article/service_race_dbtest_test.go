//go:build dbtest

package article_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb/article"
)

// Two updaters with the same expected_version: exactly one wins and the other gets the 409 with the current article. The updaters are held at
// a barrier on the article row lock: a test connection holds the row, both updaters are seen waiting in pg_locks (the first by tuple lock, the
// second queued behind it), then the lock is released.
func TestTwoUpdatersWithTheSameVersionExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "race")
	r, ws := l.r, l.ws
	a := r.create(t, ws, article.CreateInput{Title: "Race"})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM kb_articles WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, ws, a.ID)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr(fmt.Sprintf("by %d", i))})
			errs <- err
		}()
	}
	l.waitOn(t, "kb_articles", a.ID)
	l.waitForWaiters(t, 2)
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
	if n := r.ownerInt(t, ws, `SELECT version FROM kb_articles WHERE id = $1`, a.ID); n != 2 {
		t.Fatalf("version %d, want 2", n)
	}
}

// waitForWaiters blocks until n backends that hold relation locks of this database wait for a lock: the first for the row (a transaction id),
// the second for the language advisory lock the first holds. Counted in pg_locks.
func (l *lockRig) waitForWaiters(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var got int
		if err := l.probe.QueryRow(bg, `SELECT count(DISTINCT w.pid) FROM pg_locks w
WHERE w.locktype IN ('transactionid', 'advisory') AND NOT w.granted AND w.pid <> pg_backend_pid()
  AND EXISTS (SELECT 1 FROM pg_locks r WHERE r.pid = w.pid AND r.locktype = 'relation' AND r.database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d backends wait, want %d", got, n)
		}
	}
}
