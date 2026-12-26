//go:build dbtest

package customers_test

import (
	"sync"
	"testing"
)

// Lock order (issue -> request -> support): a delete queued on the request row and a link that arrives after it must never deadlock. A link that took the
// support row BEFORE the request row would hold it while the delete (holding the request) waits for it. pg_stat_database.deadlocks must not move.
func TestInterleaveDeleteAndLinkNeverDeadlock(t *testing.T) {
	q := newReqRig(t, "il9", nil)
	l := newLockRigWith(t, q.rig)
	r := q.req(t, "admin", q.c1, "a")
	q.link(t, r, 1)
	before := q.ownerInt(t, `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_requests WHERE id = $1 FOR UPDATE`, r)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = q.svc.DeleteRequest(deadline(t, q.rig), q.actor("admin"), r) }()
	l.waiters(t, 1)
	go func() {
		defer wg.Done()
		_, _ = q.svc.LinkRequest(deadline(t, q.rig), q.actor("admin"), r, q.issue(1).String())
	}()
	l.waiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	if after := q.ownerInt(t, `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`); after != before {
		t.Fatalf("%d deadlock(s) between delete and link", after-before)
	}
}
