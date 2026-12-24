//go:build dbtest

package customers_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// P1: every page renews the claim (Progress) and a lost claim (cancelled ctx) stops the loop with no further writes.
func TestHealthJobRenewsTheClaimPerPageAndStopsWhenItIsLost(t *testing.T) {
	r, _ := healthRig(t, "hclaim")
	r.bulkCustomers(t, 7) // 8 active customers: pages of 3 -> 3 pages
	r.put(t, "admin", cfgIn(true))
	b, _ := json.Marshal(customers.HealthPayload{Mode: "workspace"})
	beats := 0
	run := jobs.Run{Workspace: r.ws, Payload: b, Progress: func(_, _ int) { beats++ }, Heartbeat: func() { beats++ }}
	if err := (customers.HealthJob{DB: r.h, Batch: 3}).Run(r.ctx, run); err != nil || beats < 3 {
		t.Fatalf("beats %d err %v", beats, err)
	}
	r.owner(t, `UPDATE customers SET health_score = NULL, health_band = NULL, health_signals = NULL, health_computed_at = NULL`)
	ctx, cancel := context.WithCancelCause(r.ctx)
	defer cancel(nil)
	beats = 0
	run.Progress = func(_, _ int) {
		if beats++; beats == 1 {
			cancel(errors.New("lease lost"))
		}
	}
	run.Heartbeat = nil
	if err := (customers.HealthJob{DB: r.h, Batch: 3}).Run(ctx, run); err == nil {
		t.Fatal("a lost claim did not stop the job")
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND health_computed_at IS NOT NULL`, r.ws); n != 3 {
		t.Fatalf("%d customers written after the claim was lost, want only the first page (3)", n)
	}
}

func TestReconcileJobRenewsTheClaimPerPageAndStopsWhenItIsLost(t *testing.T) {
	r, _ := healthRig(t, "rclaim")
	r.bulkCustomers(t, 7)
	beats := 0
	run := jobs.Run{Workspace: r.ws, Progress: func(_, _ int) { beats++ }}
	if err := (customers.ReconcileJob{DB: r.h, Batch: 3}).Run(r.ctx, run); err != nil || beats < 3 {
		t.Fatalf("beats %d err %v", beats, err)
	}
	ctx, cancel := context.WithCancelCause(r.ctx)
	defer cancel(nil)
	beats = 0
	run.Progress = func(_, _ int) {
		if beats++; beats == 1 {
			cancel(errors.New("lease lost"))
		}
	}
	if err := (customers.ReconcileJob{DB: r.h, Batch: 3}).Run(ctx, run); err == nil || beats != 1 {
		t.Fatalf("beats %d err %v", beats, err)
	}
}

func TestRebaseJobStopsWhenTheClaimIsLost(t *testing.T) {
	r, m := fxRig(t, "fxclaim")
	for i, cur := range []string{"EUR", "EUR", "EUR", "EUR", "EUR"} {
		r.addARR(t, "E"+string(rune('A'+i)), cur, int64(1000+i))
	}
	if _, err := r.svc.PutFXRates(r.ctx, r.actor("admin"), customers.FXInput{Base: "USD", Rates: nums("EUR", "0.9")}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancelCause(r.ctx)
	defer cancel(nil)
	beats := 0
	run := jobs.Run{Workspace: r.ws, Progress: func(_, _ int) {
		if beats++; beats == 1 {
			cancel(errors.New("lease lost"))
		}
	}}
	if err := r.rebaseJob(t, m, &memNotifier{}, 2).Run(ctx, run); err == nil || beats != 1 {
		t.Fatalf("beats %d err %v", beats, err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND arr_base_cents IS NOT NULL`, r.ws); n != 2 {
		t.Fatalf("%d rows converted after the claim was lost, want only the first batch (2)", n)
	}
}
