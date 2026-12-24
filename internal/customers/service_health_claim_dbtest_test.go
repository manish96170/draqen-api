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

// round 5: the RETRY loops renew the claim once per chunk and stop on a lost claim before the next chunk writes.
func (r *rig) lockedTrio(t *testing.T) (release func()) {
	t.Helper()
	a, b, c := r.insertRaw(t, "RA", ""), r.insertRaw(t, "RB", ""), r.insertRaw(t, "RC", "")
	ra, rb, rc := r.lockRow(t, a), r.lockRow(t, b), r.lockRow(t, c)
	return func() { ra(); rb(); rc() }
}

func TestHealthRetryRenewsPerChunkAndStopsOnALostClaim(t *testing.T) {
	r, _ := healthRig(t, "hretry")
	rel := r.lockedTrio(t)
	r.owner(t, `DELETE FROM customers WHERE id NOT IN (SELECT id FROM customers WHERE name IN ('RA','RB','RC'))`)
	r.put(t, "admin", cfgIn(true))
	b, _ := json.Marshal(customers.HealthPayload{Mode: "workspace"})
	beats, inRetry := 0, false
	ctx, cancel := context.WithCancelCause(r.ctx)
	defer cancel(nil)
	cancelAt := 0
	run := jobs.Run{Workspace: r.ws, Payload: b, Progress: func(_, _ int) {
		if inRetry {
			if beats++; beats == cancelAt {
				cancel(errors.New("lease lost"))
			}
		}
	}}
	job := customers.HealthJob{DB: r.h, Batch: 1, BeforeRetry: func(int) { inRetry = true; rel() }}
	cancelAt = 1
	if err := job.Run(ctx, run); err == nil || beats != 1 {
		t.Fatalf("beats %d err %v", beats, err)
	}
	if n := r.ownerInt(t, `SELECT count(*) FROM customers WHERE workspace_id = $1 AND health_computed_at IS NOT NULL`, r.ws); n != 1 {
		t.Fatalf("%d rows written, want only the first retry chunk (1)", n)
	}
}

func TestReconcileRetryRenewsPerChunkAndStopsOnALostClaim(t *testing.T) {
	r, _ := healthRig(t, "rretry")
	rel := r.lockedTrio(t)
	r.owner(t, `INSERT INTO customers (id, workspace_id, name, slug, status) SELECT md5(':WS:x'||g)::uuid, ':WS:', 'X'||g, 'x'||g, 'active' FROM generate_series(1,0) g`)
	ctx, cancel := context.WithCancelCause(r.ctx)
	defer cancel(nil)
	beats, inRetry := 0, false
	run := jobs.Run{Workspace: r.ws, Progress: func(_, _ int) {
		if inRetry {
			if beats++; beats == 1 {
				cancel(errors.New("lease lost"))
			}
		}
	}}
	job := customers.ReconcileJob{DB: r.h, Batch: 1, BeforeRetry: func(int) { inRetry = true; rel() }}
	if err := job.Run(ctx, run); err == nil || beats != 1 {
		t.Fatalf("beats %d err %v", beats, err)
	}
}
