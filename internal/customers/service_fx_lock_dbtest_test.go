//go:build dbtest

package customers_test

import (
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func (m *memFX) set(t customers.Table) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st = customers.FXStored{Found: true, Table: t, Version: m.st.Version + 1}
}

func tableOf(t *testing.T, base string, rates map[string]string) customers.Table {
	t.Helper()
	in, err := customers.ParseTable(base, nums2(rates), ptr("2026-12-01"), bgNow())
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// P1-1: a customer write that converts ARR holds the shared FX lock; a table save (exclusive, lock order step 0) cannot interleave. The save is simulated by
// the holder connection taking the same lock; the create queues behind it (pg_locks, no sleep), reads the NEW table after the save commits, and the rebase
// that follows leaves every row at the current version.
func TestCreateRacingATableSaveEndsAtTheCurrentVersion(t *testing.T) {
	r, m := fxRig(t, "fxlockc")
	a := tableOf(t, "USD", map[string]string{"EUR": "0.9"})
	m.set(a)
	r.addARR(t, "Before", "EUR", 9000)
	l := newLockRigWith(t, r)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, customers.FXLockKey(r.ws))
	var wg sync.WaitGroup
	wg.Add(1)
	var cerr error
	go func() {
		defer wg.Done()
		_, cerr = r.svc.Create(deadline(t, r), r.actor("admin"), customers.CreateInput{Name: "During", ARRCents: ptr(int64(9000)), Currency: ptr("EUR")})
	}()
	l.waiters(t, 1)
	m.set(tableOf(t, "USD", map[string]string{"EUR": "0.5"}))
	l.exec(t, `COMMIT`)
	wg.Wait()
	if cerr != nil {
		t.Fatal(cerr)
	}
	n := &memNotifier{}
	if err := r.rebaseJob(t, m, n, 0).Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	cur := m.st.Table.Version()
	if got := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND arr_cents IS NOT NULL AND arr_base_fx_version IS DISTINCT FROM $2`, r.ws, cur); got != 0 {
		t.Fatalf("%d rows not at the current version", got)
	}
	if c, _ := r.arrBase(t, "During"); c == nil || *c != 18000 {
		t.Fatalf("During: %v", c)
	}
}

func TestPatchRacingATableSaveWaitsForIt(t *testing.T) {
	r, m := fxRig(t, "fxlockp")
	m.set(tableOf(t, "USD", map[string]string{"EUR": "0.9"}))
	r.addARR(t, "Row", "EUR", 9000)
	l := newLockRigWith(t, r)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, customers.FXLockKey(r.ws))
	var wg sync.WaitGroup
	wg.Add(1)
	var perr error
	go func() {
		defer wg.Done()
		_, perr = r.svc.Update(deadline(t, r), r.actor("admin"), customers.UpdateInput{Ref: "row", ARRCents: customers.Some(ptr(int64(4500)))})
	}()
	l.waiters(t, 1)
	m.set(tableOf(t, "USD", map[string]string{"EUR": "0.5"}))
	l.exec(t, `COMMIT`)
	wg.Wait()
	if perr != nil {
		t.Fatal(perr)
	}
	if c, v := r.arrBase(t, "Row"); c == nil || *c != 9000 || v == nil || *v != m.st.Table.Version() {
		t.Fatalf("%v %v", c, v)
	}
}
