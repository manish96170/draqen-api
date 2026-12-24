//go:build dbtest

package customers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// Clearing the ARR converts nothing, stamps nothing, and still queues the edit-mode job (targeted follow-ups, trigger arr_change); the job scans nothing.
func TestClearARRQueuesAnEditModeJob(t *testing.T) {
	r, _ := fxRig(t, "fxclear")
	r.addARR(t, "Row", "USD", 100)
	before := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase' AND idempotency_key LIKE '%:c:%'`, r.ws)
	if _, err := r.svc.Update(r.ctx, r.actor("admin"), customers.UpdateInput{Ref: "row", ARRCents: customers.Some[*int64](nil), Currency: customers.Some[*string](nil)}); err != nil {
		t.Fatal(err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.arr_rebase' AND idempotency_key LIKE '%:c:%'`, r.ws); n != before+1 {
		t.Fatalf("%d edit jobs, was %d", n, before)
	}
	if c, v := r.arrBase(t, "Row"); c != nil || v != nil {
		t.Fatalf("%v %v", c, v)
	}
}

// Atomicity: when the enqueue fails the write rolls back with it (no row, no event); a created customer and its edit job are one transaction.
func TestARRWriteAndItsEnqueueRollBackTogether(t *testing.T) {
	boom := errors.New("enqueue failed")
	m := &memFX{}
	r := newRigOpts(t, "fxatomic", u05, func(o *customers.Options) {
		o.FX = m
		o.Enqueue = func(context.Context, db.Tx, string, any, jobs.JobOpts) (uuid.UUID, error) { return uuid.Nil, boom }
	})
	_, err := r.svc.Create(r.ctx, r.actor("admin"), customers.CreateInput{Name: "X", ARRCents: ptr(int64(5)), Currency: ptr("EUR")})
	if !errors.Is(err, boom) {
		t.Fatalf("%v", err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND name = 'X'`, r.ws); n != 0 {
		t.Fatalf("%d rows survived the rollback", n)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM outbox WHERE workspace_id = $1 AND type = 'customer.created'`, r.ws); n != 0 {
		t.Fatalf("%d events survived", n)
	}
}

// A, B, A with a save between two batches: the run for the superseded version stops, the newest job leaves every row at the latest values and queues its
// follow-ups once, keyed by its own settings version.
func TestSaveDuringBatchingEndsAtTheLatestValues(t *testing.T) {
	r, m := fxRig(t, "fxduring")
	for _, n := range []string{"A1", "A2", "A3"} {
		r.addARR(t, n, "EUR", 900)
	}
	put := func(rate string) {
		if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", rate), AsOf: ptr("2026-12-01")}); err != nil {
			t.Fatal(err)
		}
	}
	put("0.9")
	first := customers.RebasePayload{Mode: customers.ModeWorkspace, FXVersion: m.st.Table.Version(), SettingsVersion: m.st.Version}
	put("0.5")
	put("0.9") // back to A, settings version 3
	j := r.rebaseJob(t, m, &memNotifier{}, 1)
	if err := j.Run(bg, jobs.Run{Workspace: r.ws, Payload: mustRaw(first)}); err != nil {
		t.Fatal(err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.demand_reconcile'`, r.ws); n != 0 {
		t.Fatalf("the stale job queued %d follow-ups", n)
	}
	last := customers.RebasePayload{Mode: customers.ModeWorkspace, FXVersion: m.st.Table.Version(), SettingsVersion: 3}
	if err := j.Run(bg, jobs.Run{Workspace: r.ws, Payload: mustRaw(last)}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"A1", "A2", "A3"} {
		if c, v := r.arrBase(t, n); c == nil || *c != 1000 || v == nil || *v != m.st.Table.Version() {
			t.Errorf("%s: %v %v", n, c, v)
		}
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.demand_reconcile' AND idempotency_key LIKE '%:3'`, r.ws); n != 1 {
		t.Fatalf("%d follow-ups for settings version 3", n)
	}
}
