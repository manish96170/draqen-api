//go:build dbtest

package article_test

import (
	"context"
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

// waitForWaiters blocks until n backends of THIS test's database wait for a lock held by the test's lock holder: the first for the article row (a
// transaction id), the second for the language advisory lock the first holds. The test's own connections (holder, probe) are excluded by
// pid, the database by oid, and the poll has a deadline.
func (l *lockRig) waitForWaiters(t *testing.T, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	for {
		var got int
		if err := l.probe.QueryRow(ctx, `SELECT count(DISTINCT w.pid) FROM pg_locks w
WHERE w.locktype IN ('transactionid', 'advisory', 'tuple') AND NOT w.granted AND w.pid <> ALL($2)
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
