package billing_test

import (
	"testing"
	"time"

	"errors"
	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func TestSyncJobSetsCeilQuantityOncePerState(t *testing.T) {
	r := newRig(t)
	r.set.Policy = billing.PolicyWeighted
	r.counts = billing.SeatCounts{Internal: 5, Customer: 1}
	d := r.jobDeps()
	if err := d.SyncHandler(bg, run(nil)); err != nil || len(r.qtySets) != 1 || r.qtySets[0].Quantity != 6 {
		t.Fatalf("%v %+v", err, r.qtySets)
	}
	r.sub.Quantity = 6
	if err := d.SyncHandler(bg, run(nil)); err != nil || len(r.qtySets) != 1 {
		t.Fatalf("unchanged quantity makes no call: %v", err)
	}
}

func TestSyncJobPeakBasisNeverDecreasesInPeriod(t *testing.T) {
	r := newRig(t)
	r.basis = billing.BasisPeak
	r.clk.Set(time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC))
	r.counts.Internal = 5
	r.rows = append(r.rows, billing.LedgerRow{Kind: billing.KindSeatAdded, OccurredAt: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), After: 800, Key: "a"})
	r.sub.Quantity = 8
	if err := r.jobDeps().SyncHandler(bg, run(nil)); err != nil || len(r.qtySets) != 0 {
		t.Fatalf("quantity must hold at the period peak: %v %+v", err, r.qtySets)
	}
	r.basis = billing.BasisEOD
	if err := r.jobDeps().SyncHandler(bg, run(nil)); err != nil || len(r.qtySets) != 1 || r.qtySets[0].Quantity != 5 {
		t.Fatalf("eod basis follows the live count: %v %+v", err, r.qtySets)
	}
}

func TestSyncJobLicensedSkips(t *testing.T) {
	r := newRig(t)
	r.hosted = false
	r.counts.Internal = 9
	if err := r.jobDeps().SyncHandler(bg, run(nil)); err != nil || len(r.qtySets) != 0 {
		t.Fatalf("%v", err)
	}
}

func TestRegisterSeatJobs(t *testing.T) {
	r := newRig(t)
	reg := jobs.NewRegistry()
	if err := billing.RegisterSeatJobs(reg, r.jobDeps()); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{billing.JobSeatSnapshot, billing.JobProrationTrueup, billing.JobSyncSeatQuantity} {
		if _, ok := reg.Lookup(k); !ok {
			t.Fatalf("%s not registered", k)
		}
	}
	if err := billing.RegisterSeatJobs(jobs.NewRegistry(), billing.SeatJobDeps{}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatal(err)
	}
}
