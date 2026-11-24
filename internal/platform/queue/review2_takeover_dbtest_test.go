//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// Lease fencing covers the queue row, not a stalled worker's external effects: documented, and the stale ack is fenced.
func TestReview2GroupedLeaseTakeover(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Lease: time.Minute, ReapEvery: -1})
	m := msg("jobs-bulk", "test.noop", uuid.New(), "{}")
	m.GroupKey = "group"
	if err := q.Publish(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deliveries, release, done := make(chan queue.Delivery, 2), make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error { deliveries <- d; <-release; return nil }, queue.SubOpts{Concurrency: 2})
	}()
	first := <-deliveries
	clk.Advance(2 * time.Minute)
	if n, err := q.Reap(ctx); err != nil || n != 1 {
		t.Fatalf("reap %d: %v", n, err)
	}
	var second queue.Delivery
	select {
	case second = <-deliveries:
	case <-time.After(10 * time.Second):
		t.Fatal("takeover did not run")
	}
	if first.ID != second.ID || second.Attempt != 2 {
		t.Fatalf("wrong takeover %s %s %d", first.ID, second.ID, second.Attempt)
	}
	if err := first.Ack(); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("stale ack %v", err)
	}
	if count(t, admin, "state = 'running'") != 1 {
		t.Fatal("queue row not fenced")
	}
	cancel()
	once.Do(func() { close(release) })
	<-done
}
