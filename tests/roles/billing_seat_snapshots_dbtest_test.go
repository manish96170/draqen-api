//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
)

func TestSeatLedgerConcurrentAppendsChain(t *testing.T) {
	e := setup(t)
	const n = 50
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = appendSeat(e, t, wsA, fmt.Sprintf("seat:a:c%d", i%40)) // ten keys are sent twice
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("append %d: %v", i, err)
		}
	}
	got := column(t, e, `SELECT lpad((seats_after * 100)::bigint::text, 6, '0') || '/' || (delta_seats * 100)::bigint::text FROM billing_events WHERE workspace_id = $1`, wsA)
	if len(got) != 40 {
		t.Fatalf("rows: %d, want 40 (ten keys were replayed)", len(got))
	}
	for i, g := range got { // column sorts the text; the zero padded after value makes that the chain order
		if want := fmt.Sprintf("%06d/100", (i+1)*100); g != want {
			t.Fatalf("row %d is %s, want %s: the chain broke or a delta repeated", i, g, want)
		}
	}
}

func TestSeatSnapshotsAndPeak(t *testing.T) {
	e := setup(t)
	day := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	snap := billing.Snapshot{Workspace: wsA, Day: day, Counts: billing.SeatCounts{Internal: 3}, Billable: 300, Peak: 500, Policy: "weighted", Weights: billing.SeatWeights{"internal": 100}}
	put := func(s billing.Snapshot) {
		if err := seatTx(e, t, wsA, func(ctx context.Context) error { return billing.PgSeatStore{}.PutSnapshot(ctx, s) }); err != nil {
			t.Fatal(err)
		}
	}
	put(snap)
	snap.Billable, snap.Peak = 200, 300
	put(snap)
	read := func() []billing.SnapDay {
		var out []billing.SnapDay
		err := seatTx(e, t, wsA, func(ctx context.Context) (err error) {
			out, err = billing.PgSeatStore{}.Snapshots(ctx, wsA, day, day)
			return
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if g := read(); len(g) != 1 || g[0].EOD != 200 || g[0].Peak != 500 {
		t.Errorf("greater peak kept: %+v", g)
	}
	snap.PolicyChanged = true
	put(snap)
	if g := read(); g[0].Peak != 300 {
		t.Errorf("policy change replaces the peak: %+v", g)
	}
	if _, err := appendSeat(e, t, wsA, "seat:a:p1"); err != nil {
		t.Fatal(err)
	}
	var peak billing.Seats
	_ = seatTx(e, t, wsA, func(ctx context.Context) (err error) {
		peak, err = billing.PgSeatStore{}.PeakBetween(ctx, wsA, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		return
	})
	if peak != 100 {
		t.Errorf("peak %d, want 100", peak)
	}
	err := seatTx(e, t, wsA, func(ctx context.Context) error {
		return billing.PgSeatStore{}.PutSnapshot(ctx, billing.Snapshot{Workspace: wsB, Day: day, Policy: "weighted"})
	})
	if sqlState(err) != "42501" {
		t.Errorf("snapshot of another workspace: %v, want 42501", err)
	}
}
