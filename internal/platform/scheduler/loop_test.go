package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// A failed slot is retried within the slot (bounded); a healthy tick is never delayed by it; each slot completes once.
func TestFailedSlotRetriedAndNeverBlocksOthers(t *testing.T) {
	s := build(t, Tick{Name: "tick-bad", Cadence: time.Minute, Run: noop}, Tick{Name: "tick-good", Cadence: time.Minute, Run: noop})
	s.poll = 2 * time.Millisecond
	fc := clock.Fake(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC))
	var mu sync.Mutex
	runs := map[string]int{}
	s.lead = func(_ context.Context, tk Tick, _ time.Time) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		runs[tk.Name]++
		if tk.Name == "tick-bad" {
			return false, errors.New("injected")
		}
		return true, nil
	}
	ctx, cancel := context.WithCancel(clock.WithContext(context.Background(), fc))
	var done atomic.Bool
	go func() { _ = s.Run(ctx); done.Store(true) }()
	for range 11 {
		time.Sleep(30 * time.Millisecond)
		fc.Advance(10 * time.Second)
	}
	time.Sleep(60 * time.Millisecond)
	cancel()
	for i := 0; !done.Load() && i < 200; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if !done.Load() || runs["tick-good"] != 2 || runs["tick-bad"] <= 2 || runs["tick-bad"] > 2*maxTries {
		t.Fatalf("done=%v runs=%v (good: once per slot; bad: retried, bounded by %d per slot)", done.Load(), runs, maxTries)
	}
}
