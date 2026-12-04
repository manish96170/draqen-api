//go:build dbtest

package ratelimit_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// R3-01: a batch dated far ahead (a clock stepped back for hours) must not hold the work behind it.
func TestFarFutureBatchDoesNotBlockLaterUsage(t *testing.T) {
	e := startPG(t)
	_, fp := e.store(t)
	clk := clock.Fake(time.Now().Add(-2 * time.Hour)) // every engine id is two hours ahead of this store clock
	s, _ := ratelimit.NewPgStore(fp, ratelimit.WithPgClock(clk))
	en, err := ratelimit.New(ratelimit.Config{Store: s, Metrics: noMetrics{}, FlushAfter: 1 << 30, StoreTimeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range []string{"GET /first", "GET /second"} {
		en.Record(ratelimit.UsageEvent{Workspace: wsA, CredKind: "api_key", CredID: wsB, Endpoint: ep, Cost: 1, Status: 200})
		if err := en.Flush(bg); err != nil {
			t.Fatalf("%s: %v", ep, err)
		}
	}
	if r := usageRows(t, e); len(r) != 2 {
		t.Fatalf("rows %+v, want both", r)
	}
	if s.Skewed() != 2 {
		t.Fatalf("skewed %d, want 2 reported", s.Skewed())
	}
}

// R3-04: a stale replay of a batch that was applied is not a loss; one that left no receipt is counted (it may or may not have been applied).
func TestStaleReplayOfAppliedWorkIsNotCountedAsLoss(t *testing.T) {
	e := startPG(t)
	_, fp := e.store(t)
	clk := clock.Fake(time.Now())
	s, _ := ratelimit.NewPgStore(fp, ratelimit.WithPgClock(clk))
	b := ids.NewAt(clk.Now()).String()
	d := []ratelimit.Delta{{Key: key(wsA, "applied"), Cost: 2, Capacity: 1e6, Batch: b}}
	row := urow(wsA, time.Now(), 1, 1, b)
	if _, err := s.Merge(bg, d); err != nil || s.AddUsage(bg, []ratelimit.UsageRow{row}) != nil {
		t.Fatal("first application")
	}
	clk.Advance(24 * time.Hour)
	for i := 0; i < 2; i++ {
		if _, err := s.Merge(bg, d); err != nil || s.AddUsage(bg, []ratelimit.UsageRow{row}) != nil {
			t.Fatal("replay")
		}
	}
	if n := s.Dropped(); n != 0 {
		t.Fatalf("an applied batch replayed late was counted as lost work %d times", n)
	}
	other := ids.NewAt(clk.Now().Add(-25 * time.Hour)).String()
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "never"), Cost: 2, Capacity: 1e6, Batch: other}}); err != nil || s.Dropped() != 1 {
		t.Fatalf("a stale batch with no receipt must be counted once: %v %d", err, s.Dropped())
	}
	if err := s.AddUsage(bg, []ratelimit.UsageRow{urow(wsA, time.Now(), 1, 1, other)}); err != nil || s.Dropped() != 2 {
		t.Fatalf("stale usage with no receipt: %v %d", err, s.Dropped())
	}
}
