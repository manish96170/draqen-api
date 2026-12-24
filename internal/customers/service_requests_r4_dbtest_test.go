//go:build dbtest

package customers_test

import (
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
)

// F8 (the deadlock itself): a hard delete of a contact that the request ALREADY names holds the contact and then updates the request (ON DELETE SET NULL); an update
// that assigns THAT contact again must not hold the request row while it waits for the contact. With the contact locked first the update waits on the contact
// only, the deleter takes the request freely, and nothing deadlocks: the update ends with a typed 422 (the contact is gone). The deadlock counter observed
// through the transaction seam (SetTxRetry(-1): a victim would surface as 40P01) is the witness.
func TestContactDeleteAndRequestUpdateNeverDeadlock(t *testing.T) {
	q := newReqRig(t, "r4a", nil)
	l := newLockRigWith(t, q.rig)
	q.owner(t, `INSERT INTO customer_contacts (id, workspace_id, customer_id, email, status) VALUES (md5(':WS:ct')::uuid, ':WS:', '`+q.c1.String()+`', 'x@example.test', 'active')`)
	ct := uid2(q.ws, "ct")
	r := q.req(t, "admin", q.c1, "a")
	q.svc.SetTxRetry(-1)
	// The deleter: it holds the contact row (a hard delete locks it first) and will want the request row it must null. The delete itself is replayed as its two
	// locks, in the deleter's order, so the interleaving is deterministic.
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM customer_contacts WHERE id = $1 FOR UPDATE`, ct)
	var wg sync.WaitGroup
	var uerr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, uerr = q.svc.UpdateRequest(deadline(t, q.rig), q.actor("admin"), customers.RequestUpdate{ID: r, ContactID: customers.Some(&ct)})
	}()
	l.waiters(t, 1)                                                          // the updater waits for the contact: it must NOT be holding the request row while it waits
	l.exec(t, `SELECT 1 FROM customer_requests WHERE id = $1 FOR UPDATE`, r) // the deleter now takes the request: free only if the updater does not hold it
	l.exec(t, `DELETE FROM customer_contacts WHERE id = $1`, ct)
	l.exec(t, `COMMIT`)
	wg.Wait()
	if uerr != nil && httpStatus(uerr) != "422" {
		t.Fatalf("want the typed 422 of a vanished contact (or success), got %v", uerr)
	}
}
