//go:build dbtest

package customers_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/db"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// P1-2: an overflowing row, a deleted row, a merged-away row and an archived row: the batch converts the live ones (archived included), skips deleted and
// merged, stamps the overflow row with a NULL base and reports it; the follow-ups are queued.
func TestRebaseSelectionAndOverflowOnTheDatabase(t *testing.T) {
	r, m := fxRig(t, "fxsel")
	r.addARR(t, "Big", "EUR", 9223372036854775807)
	r.addARR(t, "Small", "EUR", 900)
	r.addARR(t, "Gone", "EUR", 900)
	r.addARR(t, "Merged", "EUR", 900)
	r.addARR(t, "Arch", "EUR", 900)
	r.owner(t, `UPDATE customers SET deleted_at = now() WHERE name = 'Gone'`)
	r.owner(t, `UPDATE customers SET merged_into_customer_id = (SELECT id FROM customers WHERE name = 'Small') WHERE name = 'Merged'`)
	r.owner(t, `UPDATE customers SET archived_at = now(), status = 'archived' WHERE name = 'Arch'`)
	in := customers.FXInput{Base: "USD", Rates: nums("EUR", "0.00000001")}
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), in); err != nil {
		t.Fatal(err)
	}
	bad := -1
	j := r.rebaseJob(t, m, &memNotifier{}, 2)
	j.Report = func(n int) { bad = n }
	if err := j.Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	if c, v := r.arrBase(t, "Big"); c != nil || v == nil || bad != 1 {
		t.Fatalf("overflow row: %v %v unconvertible %d", c, v, bad)
	}
	for _, n := range []string{"Small", "Arch"} {
		if c, v := r.arrBase(t, n); c == nil || v == nil {
			t.Errorf("%s not converted", n)
		}
	}
	for _, n := range []string{"Gone", "Merged"} {
		if _, v := r.arrBase(t, n); v != nil && *v == m.st.Table.Version() { // created under the empty default table, so a stamp exists: it must not be the current one
			t.Errorf("%s was selected", n)
		}
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.demand_reconcile'`, r.ws); n != 1 {
		t.Fatalf("%d demand_reconcile", n)
	}
	// restore of an archived customer keeps the base it already has (archived rows convert); a row edited afterwards converts with the current table
	if _, err := r.svc.Restore(r.ctx, r.actor("admin"), customers.LifeInput{Ref: "arch"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := r.arrBase(t, "Arch"); c == nil {
		t.Fatal("restore lost the base")
	}
}

// hookStore runs a hook inside the batch transaction, after the rows are converted and before the commit.
type hookStore struct {
	customers.PgStore
	hook func(ctx context.Context, q db.Querier)
}

func (h hookStore) RebaseApply(ctx context.Context, q db.Querier, ws uuid.UUID, v string, ids []uuid.UUID, bases []*int64) error {
	if err := h.PgStore.RebaseApply(ctx, q, ws, v, ids, bases); err != nil {
		return err
	}
	h.hook(ctx, q)
	return nil
}

// P2-2: a holder of a customer row (a tier move, simulated by a row lock): the batch skips the row without waiting and the run asks to retry later. While
// the batch transaction is OPEN (hook between apply and commit; pg_locks shows its shared FX lock granted) a create runs and finishes: the shared lock does
// not block writers. After the release the next run finishes and the exact values and version are stored.
func TestRebaseSkipsALockedRowAndNeverBlocksWriters(t *testing.T) {
	r, m := fxRig(t, "fxskip")
	r.addARR(t, "Held", "EUR", 900)
	r.addARR(t, "Free", "EUR", 900)
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9")}); err != nil {
		t.Fatal(err)
	}
	ver := m.st.Table.Version()
	l := newLockRigWith(t, r)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT id FROM customers WHERE workspace_id = $1 AND name = 'Held' FOR UPDATE`, r.ws)
	var held, cerr error
	var sharedHeld int
	hs := hookStore{hook: func(ctx context.Context, q db.Querier) {
		if err := q.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND mode = 'ShareLock' AND granted AND pid = pg_backend_pid()`).Scan(&sharedHeld); err != nil {
			held = err
			return
		}
		_, cerr = r.svc.Create(deadline(t, r), r.actor("admin"), customers.CreateInput{Name: "New", ARRCents: ptr(int64(5)), Currency: ptr("EUR")})
	}}
	j, err := customers.NewRebaseJob(customers.RebaseJob{DB: r.h, Store: hs, FX: m, Notifier: &memNotifier{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	if err = j.Run(ctx, jobs.Run{Workspace: r.ws}); !errors.Is(err, customers.ErrRebaseRetryLater) {
		t.Fatalf("%v", err)
	}
	if held != nil || sharedHeld != 1 || cerr != nil {
		t.Fatalf("overlap: %v shared locks held by the batch %d, create: %v", held, sharedHeld, cerr)
	}
	if c, v := r.arrBase(t, "Free"); c == nil || *c != 1000 || v == nil || *v != ver {
		t.Fatalf("Free: %v %v", c, v)
	}
	if _, v := r.arrBase(t, "Held"); v != nil && *v == ver {
		t.Fatal("the held row was converted while locked")
	}
	l.exec(t, `COMMIT`)
	hs.hook = func(context.Context, db.Querier) {}
	j.Store = hs
	if err = j.Run(bg, jobs.Run{Workspace: r.ws}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int64{"Held": 1000, "Free": 1000} {
		if c, v := r.arrBase(t, name); c == nil || *c != want || v == nil || *v != ver {
			t.Errorf("%s: %v %v", name, c, v)
		}
	}
}

// P2-1 on the database: an ARR edit queues the per-customer rebase; two edits queue two jobs.
func TestArrEditQueuesRebaseJobsPerEdit(t *testing.T) {
	r, _ := fxRig(t, "fxedit")
	r.addARR(t, "Row", "USD", 100)
	for _, v := range []int64{200, 300} {
		if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: "row", ARRCents: customers.Some(ptr(v))}); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase'`, r.ws); n != 3 {
		t.Fatalf("%d jobs, want create + 2 edits", n)
	}
}

// P1-1 on the database: A, B, A queues three distinct jobs even while the first is still queued (the key is the settings version).
func TestABAQueuesThreeRebaseJobs(t *testing.T) {
	r, _ := fxRig(t, "fxabajobs")
	for _, rate := range []string{"0.9", "0.8", "0.9"} {
		if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", rate), AsOf: ptr("2026-12-01")}); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase'`, r.ws); n != 3 {
		t.Fatalf("%d jobs", n)
	}
}
