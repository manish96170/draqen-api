//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// A defer into the past or the present is moved to now + MinDefer, so a handler cannot spin on its own job.
func TestDeferHasAFloor(t *testing.T) {
	var r *byIDRig
	r = newByIDRig(t, map[string]jobs.Func{"test.noop": func(context.Context, jobs.Run) error { return jobs.Defer(r.clk.Now().Add(-time.Hour)) }})
	ws := uuid.New()
	id := newJob(t, r.admin, &ws, jobSpec{kind: "test.noop"})
	if err := r.deliver(id, ws); err != nil {
		t.Fatal(err)
	}
	if at, _ := runAtOf(t, r, id); !at.Equal(r.clk.Now().Add(queue.MinDefer)) {
		t.Fatalf("run_at %v, want now + %v", at, queue.MinDefer)
	}
}

// Postgres path with concurrent workers: every job defers once without consuming an attempt; after the due time each runs once more and
// succeeds with attempts = 1.
func TestDeferPostgresPathConcurrentWorkers(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 10 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	ws := uuid.New()
	const total = 30
	for i := 0; i < total; i++ {
		newJob(t, admin, &ws, jobSpec{})
	}
	var mu sync.Mutex
	calls := map[string]int{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error {
			mu.Lock()
			calls[d.ID]++
			n := calls[d.ID]
			mu.Unlock()
			if n == 1 {
				return queue.Defer(clk.Now().Add(time.Minute))
			}
			return nil
		}, queue.SubOpts{Concurrency: 8})
	}()
	eventually(t, "every job deferred once", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(calls) == total
	})
	eventually(t, "all jobs back to queued", func() bool {
		return count(t, admin, "state = 'queued' AND attempts = 0 AND locked_by IS NULL AND run_at > now()") == total
	})
	clk.Advance(2 * time.Minute)
	eventually(t, "all jobs succeeded", func() bool { return count(t, admin, "state = 'succeeded'") == total })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := count(t, admin, "attempts <> 1"); n != 0 {
		t.Fatalf("%d rows with attempts <> 1", n)
	}
	mu.Lock()
	defer mu.Unlock()
	for id, n := range calls {
		if n != 2 {
			t.Fatalf("job %s ran %d times, want 2", id, n)
		}
	}
}

// A grouped job that defers keeps its group serial: the later member cannot overtake the deferred earlier one.
func TestDeferredGroupMemberStaysAheadOfItsSuccessor(t *testing.T) {
	var r *byIDRig
	r = newByIDRig(t, map[string]jobs.Func{"test.noop": func(_ context.Context, run jobs.Run) error {
		if r.calls.Load() == 1 {
			return jobs.Defer(r.clk.Now().Add(time.Minute))
		}
		return nil
	}})
	ws := uuid.New()
	g := jobs.GroupKey("test.noop", ws)
	first := newJob(t, r.admin, &ws, jobSpec{group: g})
	second := newJob(t, r.admin, &ws, jobSpec{group: g})
	if err := r.deliver(second, ws); !errors.Is(err, queue.ErrNotReady) {
		t.Fatalf("the later member must wait: %v", err)
	}
	if err := r.deliver(first, ws); err != nil {
		t.Fatal(err)
	}
	if s, a := stateOf(t, r.admin, first); s != "queued" || a != 0 {
		t.Fatalf("%s/%d", s, a)
	}
	r.clk.Advance(time.Minute)
	if err := r.deliver(second, ws); !errors.Is(err, queue.ErrNotReady) {
		t.Fatalf("the deferred earlier member is still ahead of the later one: %v", err)
	}
	if err := r.deliver(first, ws); err != nil {
		t.Fatal(err)
	}
	if err := r.deliver(second, ws); err != nil {
		t.Fatal(err)
	}
}
