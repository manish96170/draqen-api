//go:build dbtest

package customers_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// failGet is a Store whose Get fails: the create has inserted its row and the REAL enqueue has inserted its job when it is reached.
type failGet struct {
	customers.PgStore
	err error
}

func (f failGet) Get(context.Context, db.Querier, visibility.Composer, reqctx.Actor, string) (customers.Customer, error) {
	return customers.Customer{}, f.err
}

// R4-4: the REAL enqueue succeeds and inserts its job, the customer row is inserted, then a later step of the same transaction fails: the customer, its
// events AND the job row are all absent afterwards.
func TestRealEnqueueRollsBackWithTheCustomerWrite(t *testing.T) {
	boom := errors.New("late failure")
	r := newRigStore(t, "fxreal", u05, func(o *customers.Options) { o.FX = &memFX{} }, failGet{err: boom})
	_, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "Y", ARRCents: ptr(int64(5)), Currency: ptr("EUR")})
	if !errors.Is(err, boom) {
		t.Fatalf("%v", err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND name = 'Y'`, r.ws); n != 0 {
		t.Fatalf("%d customer rows survived", n)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase'`, r.ws); n != 0 {
		t.Fatalf("%d job rows survived", n)
	}
	// the control: without the failure the job IS inserted (the test would pass vacuously otherwise)
	r2 := newRigStore(t, "fxreal2", u05, func(o *customers.Options) { o.FX = &memFX{} }, customers.PgStore{})
	if _, err = r2.svc.Create(r2.ctx, r2.actor("admin"), customers.CreateInput{Name: "Y", ARRCents: ptr(int64(5)), Currency: ptr("EUR")}); err != nil {
		t.Fatal(err)
	}
	if n := r2.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase'`, r2.ws); n != 1 {
		t.Fatalf("control: %d jobs", n)
	}
}

// R4-5: between two batches of a REAL run a table is saved (settings version v+1): the old job writes nothing more, the new job brings every row to the
// newest values, and the follow-ups are queued once, keyed by the newest trigger. The save runs inside the hook of the first batch's transaction
// AFTER it applied (the transaction is open and holds its shared lock), so the PUT queues behind it on the exclusive lock: pg_locks shows the waiter,
// then the batch commits and the PUT proceeds.
func TestSaveBetweenBatchesInTheDatabase(t *testing.T) {
	r, m := fxRig(t, "fxbetween")
	for _, n := range []string{"B1", "B2", "B3", "B4"} {
		r.addARR(t, n, "EUR", 900)
	}
	put := func(rate string) {
		if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", rate), AsOf: ptr("2026-12-01")}); err != nil {
			t.Fatal(err)
		}
	}
	put("0.9")
	old := customers.RebasePayload{Mode: customers.ModeWorkspace, FXVersion: m.st.Table.Version(), SettingsVersion: m.st.Version}
	l := newLockRigWith(t, r)
	var wg sync.WaitGroup
	applied := 0
	hs := hookStore{hook: func(ctx context.Context, q db.Querier) {
		if applied++; applied != 1 {
			return
		}
		wg.Add(1)
		go func() { defer wg.Done(); put("0.5") }()
		l.waiters(t, 1) // the PUT waits for the exclusive FX lock behind this open batch
	}}
	j, err := customers.NewRebaseJob(customers.RebaseJob{DB: r.h, Store: hs, FX: m, Notifier: &memNotifier{}, Batch: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err = j.Run(bg, jobs.Run{Workspace: r.ws, Payload: mustRaw(old)}); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if applied != 1 {
		t.Fatalf("the old job wrote %d batches, want exactly the first", applied)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND arr_base_cents = 1800`, r.ws); n != 0 {
		t.Fatal("a row has the new value before the new job ran")
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND arr_base_cents = 1000`, r.ws); n != 2 {
		t.Fatalf("%d rows at the old value, want exactly the first batch of 2", n)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.demand_reconcile'`, r.ws); n != 0 {
		t.Fatalf("the superseded job queued %d follow-ups", n)
	}
	hs.hook = func(context.Context, db.Querier) {}
	j.Store = hs
	cur := customers.RebasePayload{Mode: customers.ModeWorkspace, FXVersion: m.st.Table.Version(), SettingsVersion: m.st.Version}
	if err = j.Run(bg, jobs.Run{Workspace: r.ws, Payload: mustRaw(cur)}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"B1", "B2", "B3", "B4"} {
		if c, v := r.arrBase(t, n); c == nil || *c != 1800 || v == nil || *v != m.st.Table.Version() {
			t.Errorf("%s: %v %v", n, c, v)
		}
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.demand_reconcile'`, r.ws); n != 1 {
		t.Fatalf("%d follow-ups", n)
	}
}
