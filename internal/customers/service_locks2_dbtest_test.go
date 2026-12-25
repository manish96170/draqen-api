//go:build dbtest

package customers_test

import (
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// V5a: a customer create takes the tier rows (S) BEFORE the creators' advisory lock. A tier writer holds the tier FOR UPDATE and then wants the creators' lock.
func TestCustomerCreateLocksTheTierBeforeTheCreatorsLock(t *testing.T) {
	r := newRig(t, "lo5", u05)
	l := newLockRigWith(t, r)
	r.svc.SetTxRetry(-1)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_tiers WHERE id = $1 FOR UPDATE`, r.tier(1))
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = r.svc.Create(deadline(t, r), r.actor("admin"), customers.CreateInput{Name: "Lock Order Co", TierID: ptr(r.tier(1))})
	}()
	l.waiters(t, 1)
	free := r.ownerInt(t, `SELECT CASE WHEN pg_try_advisory_xact_lock(hashtextextended($1::text, 0)) THEN 1 ELSE 0 END`, customers.CreateLockKey(r.ws))
	l.exec(t, `COMMIT`)
	wg.Wait()
	if free != 1 {
		t.Fatal("the waiting creator already holds the creators' advisory lock while it waits for a tier row")
	}
}

// V5b: the tier archive locks the source and target tiers in ASCENDING id order whatever their roles.
func TestArchiveTierLocksBothTiersInAscendingOrder(t *testing.T) {
	r := newRig(t, "lo6", u05)
	l := newLockRigWith(t, r)
	lo, hi := r.tier(1), r.tier(2)
	if lo.String() > hi.String() {
		lo, hi = hi, lo
	}
	r.svc.SetTxRetry(-1)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_tiers WHERE id = $1 FOR UPDATE`, lo)
	var wg sync.WaitGroup
	var err error
	wg.Add(1)
	go func() {
		defer wg.Done()
		err = r.svc.ArchiveTier(deadline(t, r), r.actor("admin"), customers.ArchiveTierInput{Ref: hi.String(), MoveTo: &lo})
	}()
	l.waiters(t, 1)
	// the archive waits for the LOWER tier: it must not hold the higher one (NOWAIT fails at once if it does)
	_, probeErr := r.ownerConn(t).Exec(bg, `SELECT 1 FROM customer_tiers WHERE id = $1 FOR UPDATE NOWAIT`, hi)
	l.exec(t, `COMMIT`)
	wg.Wait()
	if probeErr != nil {
		t.Fatalf("the archive already holds the higher tier while it waits for the lower one: %v", probeErr)
	}
	_ = err
}
