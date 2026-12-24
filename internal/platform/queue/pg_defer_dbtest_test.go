//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func runAtOf(t *testing.T, r *byIDRig, id uuid.UUID) (runAt time.Time, lockedBy string) {
	t.Helper()
	if err := r.admin.QueryRow(context.Background(), `SELECT run_at, coalesce(locked_by, '') FROM jobs WHERE id = $1`, id).Scan(&runAt, &lockedBy); err != nil {
		t.Fatal(err)
	}
	return runAt, lockedBy
}

// SQS pointer path: a defer returns the attempt, puts the row back to queued at the requested time and acks the message; the job runs again at
// the due time with attempt 1, and a delivery before that is answered not_due.
func TestDeferPointerPathKeepsTheAttemptAndRunsAtTheDueTime(t *testing.T) {
	var r *byIDRig
	var attempts []int
	r = newByIDRig(t, map[string]jobs.Func{"test.noop": func(_ context.Context, run jobs.Run) error {
		attempts = append(attempts, run.Attempt)
		if len(attempts) == 1 {
			return jobs.Defer(r.clk.Now().Add(time.Hour))
		}
		return nil
	}})
	ws := uuid.New()
	id := newJob(t, r.admin, &ws, jobSpec{kind: "test.noop"})
	due := r.clk.Now().Add(time.Hour)
	if err := r.deliver(id, ws); err != nil {
		t.Fatalf("a defer acks the message: %v", err)
	}
	if s, a := stateOf(t, r.admin, id); s != "queued" || a != 0 {
		t.Fatalf("after the defer %s/%d, want queued/0", s, a)
	}
	if at, by := runAtOf(t, r, id); !at.Equal(due) || by != "" {
		t.Fatalf("run_at %v locked_by %q, want %v and none", at, by, due)
	}
	if err := r.deliver(id, ws); !errors.Is(err, queue.ErrNotReady) {
		t.Fatalf("before the due time: %v", err)
	}
	r.clk.Advance(time.Hour)
	if err := r.deliver(id, ws); err != nil {
		t.Fatal(err)
	}
	if s, a := stateOf(t, r.admin, id); s != "succeeded" || a != 1 || len(attempts) != 2 || attempts[0] != 1 || attempts[1] != 1 {
		t.Fatalf("row %s/%d, handler attempts %v", s, a, attempts)
	}
}

// The fence: a stale worker whose claim was taken over cannot defer the job the new claimant holds; it sees a lost claim and the row is untouched.
func TestDeferStaleWorkerCannotDefer(t *testing.T) {
	enter1, enter2, release1, release2 := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var r *byIDRig
	r = newByIDRig(t, map[string]jobs.Func{"test.noop": func(_ context.Context, run jobs.Run) error {
		if run.Attempt == 1 {
			close(enter1)
			<-release1
			return jobs.Defer(r.clk.Now().Add(time.Hour))
		}
		close(enter2)
		<-release2
		return nil
	}})
	ws := uuid.New()
	id := newJob(t, r.admin, &ws, jobSpec{kind: "test.noop"})
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { first <- r.deliver(id, ws) }()
	<-enter1
	r.clk.Advance(6 * time.Minute)
	go func() { second <- r.deliver(id, ws) }()
	<-enter2
	close(release1)
	if err := <-first; !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("the stale worker must see a lost claim: %v", err)
	}
	if s, a := stateOf(t, r.admin, id); s != "running" || a != 2 {
		t.Fatalf("the stale defer changed the row of the live claim: %s/%d", s, a)
	}
	close(release2)
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if s, a := stateOf(t, r.admin, id); s != "succeeded" || a != 2 {
		t.Fatalf("row %s/%d", s, a)
	}
}

// The bound: deferrals are limited to MaxDeferAge after the first claim in total. A refused defer is an ordinary failure: the attempt is consumed,
// the message comes back, and the job ends dead when the attempts run out. Within the bound a defer is free.
func TestDeferIsBoundedByTheTotalAge(t *testing.T) {
	var r *byIDRig
	r = newByIDRig(t, map[string]jobs.Func{"test.two": func(_ context.Context, _ jobs.Run) error {
		return jobs.Defer(r.clk.Now().Add(23 * time.Hour))
	}})
	ws := uuid.New()
	id := newJob(t, r.admin, &ws, jobSpec{kind: "test.two", max: 2})
	if err := r.deliver(id, ws); err != nil {
		t.Fatal(err)
	}
	if s, a := stateOf(t, r.admin, id); s != "queued" || a != 0 {
		t.Fatalf("first defer %s/%d", s, a)
	}
	r.clk.Advance(23 * time.Hour) // another 23 h would pass the 24 h bound
	if err := r.deliver(id, ws); err == nil {
		t.Fatal("a defer past the bound must come back as a failure")
	}
	if s, a := stateOf(t, r.admin, id); s != "queued" || a != 1 {
		t.Fatalf("refused defer %s/%d, want queued/1 (an ordinary failure)", s, a)
	}
	if err := r.deliver(id, ws); err != nil {
		t.Fatalf("the last attempt is dead and acked: %v", err)
	}
	var s, e string
	if err := r.admin.QueryRow(context.Background(), `SELECT state, coalesce(last_error, '') FROM jobs WHERE id = $1`, id).Scan(&s, &e); err != nil || s != "dead" || e != "defer_limit" {
		t.Fatalf("row %s %q %v", s, e, err)
	}
}
