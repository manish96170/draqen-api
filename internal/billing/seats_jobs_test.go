package billing_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func run(p map[string]string) jobs.Run {
	b, _ := json.Marshal(p)
	return jobs.Run{Workspace: ws, Payload: b}
}

var nov = map[string]string{"period_start": "2026-11-01", "period_end": "2026-12-01"}

func (r *rig) snapRange(from, n int, billable billing.Seats, peak billing.Seats) {
	for i := range n {
		d := time.Date(2026, 11, from+i, 0, 0, 0, 0, time.UTC)
		r.snaps[d] = billing.Snapshot{Workspace: ws, Day: d, Billable: billable, Peak: peak}
	}
}

func TestSnapshotJobIdempotentPerDay(t *testing.T) {
	r := newRig(t)
	r.counts.Internal = 4
	d := r.jobDeps()
	j := run(map[string]string{"day": "2026-11-09"})
	for range 2 {
		if err := d.SnapshotHandler(bg, j); err != nil {
			t.Fatal(err)
		}
	}
	s := r.snaps[time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)]
	if len(r.snaps) != 1 || s.Billable != 400 {
		t.Fatalf("%+v", r.snaps)
	}
	if err := d.SnapshotHandler(bg, run(map[string]string{"day": "9/11"})); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("bad day: %v", err)
	}
	if err := d.SnapshotHandler(bg, jobs.Run{Workspace: ws}); err != nil || len(r.snaps) != 2 {
		t.Fatalf("no payload means today: %v %d", err, len(r.snaps))
	}
}

func TestTrueupJobCreditOffAndOn(t *testing.T) {
	for _, c := range []struct {
		credit bool
		want   int64
	}{{false, 333}, {true, 0}} {
		r := newRig(t)
		r.credit = c.credit
		r.snapRange(1, 10, 600, 600)
		r.snapRange(11, 10, 400, 400)
		r.snapRange(21, 10, 500, 500)
		if err := r.jobDeps().TrueupHandler(bg, run(nov)); err != nil {
			t.Fatal(err)
		}
		if c.want == 0 {
			if len(r.invItems) != 0 || r.rows[0].Status != billing.StatusSkipped || len(r.emitted) != 0 {
				t.Fatalf("credit=%v zero must skip: %+v", c.credit, r.rows)
			}
			continue
		}
		if len(r.invItems) != 1 || r.invItems[0].AmountCents != c.want || r.invItems[0].IdempotencyKey != "trueup:"+ws.String()+":2026-11-01" {
			t.Fatalf("credit=%v: %+v", c.credit, r.invItems)
		}
		if r.rows[0].Status != billing.StatusApplied || r.rows[0].UnitCents != 1000 || len(r.emitted) != 1 || r.emitted[0].Type != "billing.trueup_applied" {
			t.Fatalf("%+v %+v", r.rows, r.emitted)
		}
	}
}

func TestTrueupJobBasisPeak(t *testing.T) {
	r := newRig(t)
	r.basis = billing.BasisPeak
	r.snapRange(1, 30, 500, 500)
	d := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	r.snaps[d] = billing.Snapshot{Workspace: ws, Day: d, Billable: 500, Peak: 600}
	if err := r.jobDeps().TrueupHandler(bg, run(nov)); err != nil || len(r.invItems) != 1 || r.invItems[0].AmountCents != 33 {
		t.Fatalf("%v %+v", err, r.invItems)
	}
}

func TestTrueupJobRetryNeverDoubleCharges(t *testing.T) {
	r := newRig(t)
	r.snapRange(1, 30, 600, 600)
	r.failItem = 1
	d := r.jobDeps()
	if err := d.TrueupHandler(bg, run(nov)); !errors.Is(err, billing.ErrProviderFailed) {
		t.Fatalf("got %v", err)
	}
	if r.rows[0].Status != billing.StatusPending || r.rows[0].Kind != billing.KindTrueupComputed {
		t.Fatalf("%+v", r.rows)
	}
	r.snapRange(1, 30, 900, 900)
	for range 3 {
		if err := d.TrueupHandler(bg, run(nov)); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.rows) != 1 || len(r.invItems) != 1 || r.invItems[0].AmountCents != 1000 || len(r.emitted) != 1 {
		t.Fatalf("pending row keeps its amount, one charge: rows=%d items=%+v", len(r.rows), r.invItems)
	}
}

func TestTrueupJobHostedOnlyAndBadInput(t *testing.T) {
	r := newRig(t)
	r.snapRange(1, 30, 900, 900)
	r.hosted = false
	if err := r.jobDeps().TrueupHandler(bg, run(nov)); err != nil || len(r.rows) != 0 {
		t.Fatalf("licensed deployments skip: %v", err)
	}
	r.hosted = true
	for _, p := range []map[string]string{{}, {"period_start": "2026-11-01", "period_end": "2026-11-01"}, {"period_start": "x", "period_end": "y"}} {
		if err := r.jobDeps().TrueupHandler(bg, run(p)); !errors.Is(err, billing.ErrInvalidInput) {
			t.Fatalf("%v: %v", p, err)
		}
	}
}

func TestTrueupJobUsesAnnualPeriodDays(t *testing.T) {
	r := newRig(t)
	r.snapRange(1, 15, 600, 600)
	r.snapRange(16, 15, 500, 500)
	p := map[string]string{"period_start": "2026-11-01", "period_end": "2026-11-16"}
	if err := r.jobDeps().TrueupHandler(bg, run(p)); err != nil || r.invItems[0].AmountCents != 1000 {
		t.Fatalf("N is the length of the period given: %v %+v", err, r.invItems)
	}
}
