package billing_test

import (
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
)

func TestSetPolicyWritesLedgerEventAndImmediateSnapshot(t *testing.T) {
	r := newRig(t)
	r.counts = billing.SeatCounts{Internal: 2, Customer: 4, Guest: 4}
	if err := r.svc.SetPolicy(bg, ws, uid(7), uid(50), billing.PolicyInternalOnly, nil); err != nil {
		t.Fatal(err)
	}
	if len(r.rows) != 1 || r.rows[0].Kind != billing.KindPolicyChanged || r.rows[0].After != 200 {
		t.Fatalf("%+v", r.rows)
	}
	s := r.snaps[billing.UTCDay(r.clk.Now())]
	if s.Policy != billing.PolicyInternalOnly || s.Billable != 200 || !s.PolicyChanged {
		t.Fatalf("snapshot %+v", s)
	}
	if len(r.emitted) != 1 || r.emitted[0].Type != "seat.changed" {
		t.Fatalf("emitted %+v", r.emitted)
	}
	if err := r.svc.SetPolicy(bg, ws, uid(7), uid(51), billing.PolicyInternalOnly, nil); err != nil || len(r.rows) != 1 {
		t.Fatalf("same policy again is a no-op: %v %d", err, len(r.rows))
	}
	if err := r.svc.SetPolicy(bg, ws, uid(7), uid(52), "bogus", nil); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("got %v", err)
	}
}

func TestSnapshotSetsGaugesAndPeak(t *testing.T) {
	r := newRig(t)
	r.set.Policy = billing.PolicyWeighted
	r.counts = billing.SeatCounts{Internal: 2, Customer: 1}
	r.rows = append(r.rows, billing.LedgerRow{Kind: billing.KindSeatAdded, OccurredAt: r.clk.Now().Add(-time.Hour), After: 700, Key: "k"})
	if err := r.svc.SnapshotDay(bg, ws, r.clk.Now(), false); err != nil {
		t.Fatal(err)
	}
	s := r.snaps[billing.UTCDay(r.clk.Now())]
	if s.Billable != 225 || s.Peak != 700 || r.gauges["seats_active"] != 3 || r.gauges["seats_billed"] != 3 {
		t.Fatalf("%+v %v", s, r.gauges)
	}
}

func TestNewSeatServiceNeedsPorts(t *testing.T) {
	if _, err := billing.NewSeatService(billing.SeatDeps{}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatal(err)
	}
}

func TestSetPolicyReplacesThePeakOfTheOldPolicy(t *testing.T) {
	r := newRig(t)
	r.counts = billing.SeatCounts{Internal: 2, Customer: 4}
	r.rows = append(r.rows, billing.LedgerRow{Kind: billing.KindSeatAdded, OccurredAt: r.clk.Now().Add(-time.Hour), After: 600, Key: "old"})
	if err := r.svc.SetPolicy(bg, ws, uid(7), uid(50), billing.PolicyInternalOnly, nil); err != nil {
		t.Fatal(err)
	}
	if s := r.snaps[billing.UTCDay(r.clk.Now())]; s.Peak != 200 {
		t.Fatalf("peak under the old policy must not carry over: %+v", s)
	}
}

func TestWeightedRoundsToHundredths(t *testing.T) {
	b, err := billing.ComputeBillable(billing.SeatCounts{Customer: 100}, billing.PolicyWeighted, billing.SeatWeights{"customer": 29})
	if err != nil || b.Seats != 2900 || b.Quantity != 29 {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestZeroDeltaWritesLedgerButAnnouncesNothing(t *testing.T) {
	r := newRig(t)
	r.counts.Internal = 3
	c := billing.NewSeatConsumer(r.svc)
	_ = c.Handle(bg, env("member.unsuspended", uid(1), uid(4), r.clk.Now()))
	_ = c.Handle(bg, env("member.unsuspended", uid(2), uid(5), r.clk.Now()))
	if len(r.rows) != 2 || len(r.emitted) != 1 || len(r.enqueued) != 1 || r.rows[1].Delta != 0 {
		t.Fatalf("rows=%d emitted=%d jobs=%d", len(r.rows), len(r.emitted), len(r.enqueued))
	}
}
