//go:build dbtest

package queue_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// A read error in the claim statement or in the payload load never claims or delivers: the row stays queued, with its attempt returned.
func TestReadErrorsNeverClaimAndNeverLookEmpty(t *testing.T) {
	admin, app, sys := startPG(t)
	base := openDB(t, app, sys)
	for _, on := range []string{"FOR UPDATE SKIP LOCKED", "SELECT workspace_id, kind, payload"} {
		m := &rec{}
		f := &faultDB{DB: base, on: on}
		q := queue.NewPostgresWith(f, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Metrics: m, ReapEvery: -1})
		if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
			t.Fatal(err)
		}
		var called atomic.Int64
		ctx, cancel := context.WithCancel(context.Background())
		go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { called.Add(1); return nil }, queue.SubOpts{})
		want := 3.0
		if on != "FOR UPDATE SKIP LOCKED" {
			want = 1 // a failed payload read is charged to the row (back-off), so it is not retried at once
		}
		eventually(t, "claim errors counted for "+on, func() bool { return m.get("queue_claim_errors_total") >= want })
		cancel()
		time.Sleep(50 * time.Millisecond)
		clean := "state <> 'queued' OR attempts <> 0"
		if on != "FOR UPDATE SKIP LOCKED" {
			clean = "state <> 'queued' OR attempts <> 1 OR last_error <> 'load_failed'"
		}
		if called.Load() != 0 || count(t, admin, clean) != 0 {
			t.Fatalf("%s: handler called %d times or row left claimed", on, called.Load())
		}
		if f.hits.Load() == 0 {
			t.Fatalf("%s: fault never hit (test would pass vacuously)", on)
		}
		admin.Exec(context.Background(), `DELETE FROM jobs`)
	}
}

func TestFairnessReadErrorClaimsNothing(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	m := &rec{}
	skip := func(context.Context, string) ([]uuid.UUID, error) { return nil, errInjected }
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Metrics: m, Skip: skip, ReapEvery: -1})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { t.Error("delivered"); return nil }, queue.SubOpts{})
	eventually(t, "errors counted", func() bool { return m.get("queue_claim_errors_total") >= 2 })
	cancel()
	if count(t, admin, "state <> 'queued'") != 0 {
		t.Fatal("row claimed on a fairness read error")
	}
}

func TestFairnessSkipsWorkspace(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	noisy, quiet := uuid.New(), uuid.New()
	skip := func(context.Context, string) ([]uuid.UUID, error) { return []uuid.UUID{noisy}, nil }
	q := queue.NewPostgresWith(d, newClock(), queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{Skip: skip, ReapEvery: -1})
	_ = q.Publish(context.Background(), msg("jobs-bulk", "test.noop", noisy, `{}`), msg("jobs-bulk", "test.noop", quiet, `{}`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{})
	eventually(t, "quiet job done", func() bool { return count(t, admin, "state = 'succeeded'") == 1 })
	time.Sleep(100 * time.Millisecond)
	if count(t, admin, "state = 'queued' AND workspace_id = '"+noisy.String()+"'") != 1 {
		t.Fatal("skipped workspace was claimed")
	}
}

// A persistent load failure must back off like a claim failure, not re-claim the same row in a tight loop (review M03).
func TestLoadFailureBacksOff(t *testing.T) {
	_, app, sys := startPG(t)
	f := &faultDB{DB: openDB(t, app, sys), on: "SELECT workspace_id, kind, payload"}
	q := queue.NewPostgresWith(f, newClock(), queue.PGOpts{IdleBackoff: 100 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	if err := q.Publish(context.Background(), msg("jobs-bulk", "test.noop", uuid.New(), `{}`)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = q.Subscribe(ctx, "jobs-bulk", func(context.Context, queue.Delivery) error { return nil }, queue.SubOpts{})
	}()
	time.Sleep(time.Second)
	cancel()
	<-done
	if n := f.hits.Load(); n > 15 {
		t.Fatalf("load retried %d times in 1 s with a 100 ms back-off", n)
	}
}
