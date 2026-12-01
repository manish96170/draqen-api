package scheduler

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// A due a second either side of the nominal boundary names one slot; genuinely adjacent dues stay distinct.
func TestJitterAroundBoundaryIsOneSlot(t *testing.T) {
	tk := Tick{Cadence: time.Minute}
	nominal := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	if a, b := slotOf(tk, nominal.Add(-time.Second)), slotOf(tk, nominal.Add(time.Second)); !a.Equal(b) || !a.Equal(nominal) {
		t.Fatalf("%s / %s", a, b)
	}
	if a, b := slotOf(tk, nominal), slotOf(tk, nominal.Add(time.Minute)); a.Equal(b) {
		t.Fatal("adjacent dues must be distinct")
	}
	if got := slotOf(Tick{Cadence: time.Second}, nominal); !got.Equal(nominal) {
		t.Fatalf("1s cadence: %s", got)
	}
}

// A contender that finds the leader open is retried every poll until the slot ends, not given up after maxTries.
func TestBusyIsRetriedUntilSlotEnds(t *testing.T) {
	s := build(t, Tick{Name: "tick-a", Cadence: time.Minute, Run: noop})
	s.poll = 2 * time.Millisecond
	fc := clock.Fake(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC))
	var calls atomic.Int64
	s.lead = func(context.Context, Tick, time.Time) (bool, error) {
		if calls.Add(1) < 3*maxTries {
			return false, ErrLeaderBusy
		}
		return false, nil
	}
	ctx, cancel := context.WithCancel(clock.WithContext(context.Background(), fc))
	done := make(chan struct{})
	go func() { _ = s.Run(ctx); close(done) }()
	for i := 0; i < 400 && calls.Load() < 3*maxTries; i++ {
		time.Sleep(5 * time.Millisecond)
		fc.Advance(5 * time.Millisecond)
	}
	cancel()
	<-done
	if calls.Load() < 3*maxTries {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestRoundRobinInterleavesWorkspaces(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	in := []PendingJob{{Workspace: a}, {Workspace: a}, {Workspace: a}, {Workspace: b}}
	out := roundRobin(in)
	if out[0].Workspace != a || out[1].Workspace != b || out[2].Workspace != a {
		t.Fatalf("%v", out)
	}
}

func TestFenceNeedsLeaderTransaction(t *testing.T) {
	if err := Fence(context.Background()); !errors.Is(err, ErrNoTx) {
		t.Fatal(err)
	}
}

// The wait for leader capacity is part of the tick budget.
func TestCapacityWaitCountsAgainstBudget(t *testing.T) {
	s := build(t, Tick{Name: "tick-a", Cadence: time.Minute, Run: noop})
	s.slots <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := s.leadSlot(ctx, Tick{Name: "tick-a"}, time.Time{}); !errors.Is(err, ErrBusy) || time.Since(start) > time.Second {
		t.Fatalf("err=%v after %v", err, time.Since(start))
	}
}
