//go:build dbtest

package customers_test

import (
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// P1-3: the cycle PATCH (tier B share, then the creators' lock) / create (the creators' lock, then tier A) / archive (tier A, then tier B). A test
// connection plays the archive exactly as ArchiveTier does it (tier lock, tier A row, then tier B row); the pg_locks poll proves both customer writers are
// parked before it asks for B. With one lock order (tier lock first) they wait for the tier lock and everything completes; with the old order the server
// reports a deadlock.
func TestTierArchiveCreateAndPatchCannotDeadlock(t *testing.T) {
	l := newLockRigWith(t, newRig(t, "p13", u05))
	r := l.r
	c := r.create(t, "admin", customers.CreateInput{Name: "Acme"})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, customers.TierLockKey(r.ws))
	l.exec(t, `SELECT 1 FROM customer_tiers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, r.tier(1))
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = r.svc.Create(deadline(t, r), r.actor("admin"), customers.CreateInput{Name: "Fresh", TierID: ptr(r.tier(1))})
	}()
	l.waiters(t, 1) // the creator holds the creators' lock and waits for tier A
	go func() {
		defer wg.Done()
		_, errs[1] = r.svc.Update(deadline(t, r), r.actor("admin"), customers.UpdateInput{Ref: c.Slug(), Name: ptr("Renamed"), Tier: customers.Some(ptr(r.tier(2)))})
	}()
	l.waiters(t, 2)
	before := l.deadlocks(t)
	l.exec(t, `SELECT 1 FROM customer_tiers WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, r.ws, r.tier(2)) // a deadlock would fail here or in a writer
	l.exec(t, `COMMIT`)
	wg.Wait()
	if d := l.deadlocks(t) - before; d != 0 { // the transaction wrapper retries a deadlock victim, so the server counter is the proof
		t.Errorf("%d deadlocks detected by the server", d)
	}
	for i, e := range errs {
		if e != nil {
			t.Errorf("writer %d: %v", i, e)
		}
	}
}

func (l *lockRig) deadlocks(t *testing.T) (n int64) {
	t.Helper()
	if err := l.probe.QueryRow(bg, `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
