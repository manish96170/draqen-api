//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// Worker A claims and stalls before completing (a crash or a long pause); the lease expires; the reaper re-queues; worker B on its own
// pool takes over and completes; A's late Ack and Nack and Extend fail by construction (its token is never reused).
func TestStaleWorkerCannotCompleteAfterTakeover(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	cfg := queue.PGConfig{Lease: time.Minute, ReapEvery: -1, WorkerID: "a"}
	qa := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, cfg)
	cfg.WorkerID = "b"
	qb := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, cfg)
	if err := qa.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
		t.Fatal(err)
	}
	stale := make(chan queue.Delivery, 1)
	release := make(chan struct{})
	actx, acancel := context.WithCancel(context.Background())
	defer acancel()
	go qa.Subscribe(actx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error { stale <- d; <-release; return nil }, queue.SubOpts{})
	d := <-stale
	if r := rowOf(t, admin, d.ID); r.State != "running" || r.Attempts != 1 {
		t.Fatalf("claimed row: %+v", r)
	}
	if n, err := qb.Reap(context.Background()); err != nil || n != 0 {
		t.Fatalf("reaper moved a live claim: %d %v", n, err)
	}
	clk.Advance(2 * time.Minute)
	if n, err := qb.Reap(context.Background()); err != nil || n != 1 {
		t.Fatalf("reaper: %d %v", n, err)
	}
	if r := rowOf(t, admin, d.ID); r.State != "queued" || r.Attempts != 1 {
		t.Fatalf("after reap: %+v (attempt used by the crash stays counted)", r)
	}
	var got queue.Delivery
	bctx, bcancel := context.WithCancel(context.Background())
	defer bcancel()
	go qb.Subscribe(bctx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error { got = d; return nil }, queue.SubOpts{})
	eventually(t, "B completed", func() bool { return count(t, admin, "state = 'succeeded'") == 1 })
	if got.Attempt != 2 || got.ID != d.ID {
		t.Fatalf("takeover delivery: attempt %d", got.Attempt)
	}
	for name, err := range map[string]error{"ack": d.Ack(), "nack": d.Nack(0), "extend": d.Extend(time.Minute)} {
		if !errors.Is(err, queue.ErrLeaseLost) {
			t.Fatalf("stale %s returned %v, want ErrLeaseLost", name, err)
		}
	}
	if r := rowOf(t, admin, d.ID); r.State != "succeeded" || r.Attempts != 2 {
		t.Fatalf("stale calls changed the row: %+v", r)
	}
	close(release)
}

// The same, but the stale worker's claim is taken while B already RUNS the job again: the token differs, so A still cannot finish it.
func TestStaleTokenCannotFinishRunningTakeover(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	cfg := queue.PGConfig{Lease: time.Minute, ReapEvery: -1}
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, cfg)
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	ds := make(chan queue.Delivery, 2)
	hold := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer close(hold)
	go q.Subscribe(ctx, "jobs-bulk", func(_ context.Context, d queue.Delivery) error { ds <- d; <-hold; return nil }, queue.SubOpts{Concurrency: 2})
	first := <-ds
	clk.Advance(2 * time.Minute)
	if _, err := q.Reap(context.Background()); err != nil {
		t.Fatal(err)
	}
	second := <-ds
	if second.ID != first.ID || second.Attempt != 2 {
		t.Fatalf("second delivery %+v", second)
	}
	if err := first.Ack(); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("stale ack on a running takeover: %v", err)
	}
	if r := rowOf(t, admin, first.ID); r.State != "running" || r.Attempts != 2 {
		t.Fatalf("row: %+v", r)
	}
}

func TestBackoffThenDeadAfterMaxAttempts(t *testing.T) {
	admin, app, sys := startPG(t)
	clk := newClock()
	m := &rec{}
	var lives []queue.Life
	cfg := queue.PGConfig{ReapEvery: -1, Metrics: m, OnLife: func(_ context.Context, _ db.Tx, l queue.Life) error { lives = append(lives, l); return nil }}
	q := queue.NewPostgresWith(openDB(t, app, sys), clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, cfg)
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.two", uuid.New(), `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return errors.New("boom") }, queue.SubOpts{})
	eventually(t, "first failure queued with backoff", func() bool {
		return count(t, admin, "state = 'queued' AND attempts = 1 AND run_at > now() - interval '1 day'") == 1
	})
	var runAt time.Time
	_ = admin.QueryRow(context.Background(), `SELECT run_at FROM jobs`).Scan(&runAt)
	if want := clk.Now().Add(30 * time.Second); !runAt.Equal(want) {
		t.Fatalf("run_at %v, want now+30s %v", runAt, want)
	}
	time.Sleep(100 * time.Millisecond)
	if count(t, admin, "attempts = 1") != 1 {
		t.Fatal("retried before the backoff elapsed")
	}
	clk.Advance(31 * time.Second)
	eventually(t, "dead after max_attempts=2", func() bool { return count(t, admin, "state = 'dead' AND attempts = 2") == 1 })
	if m.get("job_dead_total") != 1 {
		t.Fatalf("job_dead_total %v", m.get("job_dead_total"))
	}
	if last := lives[len(lives)-1]; last.Event != "dead" || last.Attempt != 2 {
		t.Fatalf("last life %+v", last)
	}
}

func TestPermanentErrorIsDeadAtOnce(t *testing.T) {
	admin, app, sys := startPG(t)
	q := queue.NewPostgresWith(openDB(t, app, sys), newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return queue.Permanent(errors.New("bad input")) }, queue.SubOpts{})
	eventually(t, "dead on attempt 1", func() bool { return count(t, admin, "state = 'dead' AND attempts = 1") == 1 })
}
