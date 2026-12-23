package billing_test

import (
	"encoding/json"
	"errors"
	"math"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/billing"
)

func TestConcurrentMemberEventsChainWithoutDuplicateDeltas(t *testing.T) {
	r := newRig(t)
	r.counts.Internal = 50
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ev := billing.SeatEvent{Workspace: ws, EventID: uuid.UUID{15: byte(i + 1), 6: 0x70, 8: 0x80}, UserID: uid(byte(i + 1)), Cause: "unsuspended"}
			if err := r.svc.RecordChange(bg, ev); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var sum, prev billing.Seats
	for _, row := range r.rows {
		if row.After-row.Delta != prev {
			t.Fatalf("chain broken: before %d after %d delta %d", prev, row.After, row.Delta)
		}
		sum += row.Delta
		prev = row.After
	}
	if len(r.rows) != 50 || sum != 5000 || prev != 5000 {
		t.Fatalf("rows=%d sum=%d last=%d", len(r.rows), sum, prev)
	}
}

func TestReplayAfterConcurrentRunChangesNothing(t *testing.T) {
	r := newRig(t)
	r.counts.Internal = 2
	ev := billing.SeatEvent{Workspace: ws, EventID: uid(1), UserID: uid(2), Cause: "unsuspended"}
	for range 3 {
		if err := r.svc.RecordChange(bg, ev); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.rows) != 1 || len(r.emitted) != 1 {
		t.Fatalf("rows=%d emitted=%d", len(r.rows), len(r.emitted))
	}
}

func TestTrueupBoundaries(t *testing.T) {
	day := func(s billing.Seats) []billing.SnapDay { return []billing.SnapDay{{EOD: s, Peak: s}} }
	if _, err := billing.Trueup(billing.TrueupInput{Days: day(700), Q0: 5, Unit: math.MaxInt64, N: 1}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("max unit price must overflow cleanly: %v", err)
	}
	got, err := billing.Trueup(billing.TrueupInput{Days: day(600), Q0: 5, Unit: math.MaxInt64, N: 100})
	if err != nil || got != (math.MaxInt64+50)/100 {
		t.Fatalf("%d %v", got, err)
	}
	huge := []billing.SnapDay{{EOD: math.MaxInt64, Peak: math.MaxInt64}, {EOD: math.MaxInt64, Peak: math.MaxInt64}}
	if _, err := billing.Trueup(billing.TrueupInput{Days: huge, Q0: 0, Unit: 1, N: 1000}); err != nil {
		t.Fatalf("huge counts stay exact: %v", err)
	}
	if _, err := billing.Trueup(billing.TrueupInput{Days: huge, Q0: 0, Unit: math.MaxInt64, N: 1}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatal("overflow must error")
	}
	neg := []billing.SnapDay{{EOD: 0, Peak: 0}}
	if got, err := billing.Trueup(billing.TrueupInput{Days: neg, Q0: math.MaxInt32, Unit: math.MaxInt64, N: 1, Credit: true}); got != 0 || err != nil {
		t.Fatalf("large credit floors at 0: %d %v", got, err)
	}
}

func TestParseWeights(t *testing.T) {
	for in, want := range map[string]int64{"0": 0, "0.5": 50, "1.25": 125, "1": 100, "0.05": 5, "1000": 100000} {
		if got, err := billing.ParseWeight(in); err != nil || got != want {
			t.Errorf("%q: %d %v", in, got, err)
		}
	}
	for _, in := range []string{"", "0.123", "-1", "1e2", ".5", "1.", "1000.01", "abc", "+1", "1 "} {
		if _, err := billing.ParseWeight(in); !errors.Is(err, billing.ErrInvalidInput) {
			t.Errorf("%q must fail: %v", in, err)
		}
	}
	w, err := billing.ParseWeights([]byte(`{"internal":1,"customer":0.5,"guest":"0.25"}`))
	if err != nil || w["customer"] != 50 || w["guest"] != 25 || w["internal"] != 100 {
		t.Fatalf("%v %v", w, err)
	}
	if _, err := billing.ParseWeights([]byte(`{"guest":0.001}`)); err == nil {
		t.Fatal("3 decimals")
	}
	if w, err := billing.ParseWeights([]byte("null")); w != nil || err != nil {
		t.Fatal("null")
	}
	if billing.Seats(125).String() != "1.25" || billing.Seats(-5).String() != "-0.05" {
		t.Fatal("Seats.String")
	}
	b, _ := json.Marshal(map[string]any{"n": billing.Seats(250).Number()})
	if string(b) != `{"n":2.50}` {
		t.Fatalf("%s", b)
	}
}
