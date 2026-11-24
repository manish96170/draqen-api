//go:build dbtest

package queue_test

import (
	"context"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func TestHeartbeatKeepsClaimFromReaper(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Lease: time.Minute, ReapEvery: -1})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	in, out := make(chan queue.Delivery, 1), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer close(out)
	go q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error { in <- d; <-out; return nil }, queue.SubOpts{})
	d := <-in
	clk.Advance(50 * time.Second)
	if err := d.Extend(time.Minute); err != nil {
		t.Fatal(err)
	}
	clk.Advance(50 * time.Second)
	if n, _ := q.Reap(context.Background()); n != 0 || rowOf(t, admin, d.ID).State != "running" {
		t.Fatal("reaper took a heartbeating claim")
	}
}

func TestReaperKillsAfterMaxAttempts(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	var dead []queue.Life
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Lease: time.Minute, ReapEvery: -1,
		OnLife: func(_ context.Context, _ db.Tx, l queue.Life) error {
			if l.Event == "dead" {
				dead = append(dead, l)
			}
			return nil
		}})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.two", uuid.New(), `{}`))
	for i := 0; i < 2; i++ {
		got := make(chan struct{}, 1)
		ctx, cancel := context.WithCancel(context.Background())
		go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { got <- struct{}{}; select {} }, queue.SubOpts{})
		<-got
		cancel()
		clk.Advance(2 * time.Minute)
		if n, err := q.Reap(context.Background()); n != 1 || err != nil {
			t.Fatalf("reap %d: %d %v", i, n, err)
		}
	}
	if count(t, admin, "state = 'dead' AND attempts = 2 AND last_error = 'lease_expired'") != 1 || len(dead) != 1 {
		t.Fatalf("crashing twice must end dead (lives %d)", len(dead))
	}
}
