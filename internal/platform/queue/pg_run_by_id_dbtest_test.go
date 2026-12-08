//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

// The pointer path runs the job of the ROW: its workspace, kind and payload, never the message's. A redelivery of a finished job, an unknown id or a
// canceled job runs nothing and is acked; the heartbeat moves the lease of the claim.
func TestRunByIDRunsTheRowAndRedeliveryIsIdempotent(t *testing.T) {
	var got jobs.Run
	var lease0, lease1 time.Time
	var r *byIDRig
	r = newByIDRig(t, map[string]jobs.Func{"test.noop": func(_ context.Context, run jobs.Run) error {
		got = run
		_ = r.admin.QueryRow(context.Background(), `SELECT locked_until FROM jobs WHERE id = $1`, run.ID).Scan(&lease0)
		r.clk.Advance(time.Minute)
		run.Heartbeat()
		return r.admin.QueryRow(context.Background(), `SELECT locked_until FROM jobs WHERE id = $1`, run.ID).Scan(&lease1)
	}})
	ws, forged := uuid.New(), uuid.New()
	id := newJob(t, r.admin, &ws, jobSpec{kind: "test.noop"})
	if err := r.deliver(id, forged); err != nil {
		t.Fatal(err)
	}
	if got.ID != id || got.Workspace != ws || got.Kind != "test.noop" || got.Attempt != 1 || !strings.Contains(string(got.Payload), "SECRET") {
		t.Fatalf("the handler ran %+v: it must get the row's workspace, kind and payload", got)
	}
	if !lease1.After(lease0) {
		t.Fatalf("the heartbeat did not extend the lease: %v then %v", lease0, lease1)
	}
	if s, a := stateOf(t, r.admin, id); s != "succeeded" || a != 1 {
		t.Fatalf("row %s/%d", s, a)
	}
	cancelled := newJob(t, r.admin, &ws, jobSpec{state: "canceled"})
	for _, again := range []uuid.UUID{id, id, cancelled, uuid.New()} {
		if err := r.deliver(again, ws); err != nil {
			t.Fatalf("a duplicate or dead pointer must be acked: %v", err)
		}
	}
	if r.calls.Load() != 1 {
		t.Fatalf("the handler ran %d times", r.calls.Load())
	}
}

// A transient error re-queues the row at once and the message comes back; the last attempt makes the row dead and the message is acked. A permanent
// error makes it dead on the first attempt and acks. Only the type of an error reaches the row.
func TestRunByIDClassifiesFailures(t *testing.T) {
	fail := errors.New("PII-ADDRESS")
	r := newByIDRig(t, map[string]jobs.Func{
		"test.two":  func(context.Context, jobs.Run) error { return fail },
		"test.noop": func(context.Context, jobs.Run) error { return queue.Permanent(fail) },
	})
	ws := uuid.New()
	two := newJob(t, r.admin, &ws, jobSpec{kind: "test.two", max: 2})
	if err := r.deliver(two, ws); !errors.Is(err, fail) {
		t.Fatalf("a transient failure must return the error to the queue: %v", err)
	}
	if s, a := stateOf(t, r.admin, two); s != "queued" || a != 1 {
		t.Fatalf("after the first failure %s/%d", s, a)
	}
	if err := r.deliver(two, ws); err != nil {
		t.Fatalf("the last attempt: the row is dead and the message is acked: %v", err)
	}
	perm := newJob(t, r.admin, &ws, jobSpec{kind: "test.noop"})
	if err := r.deliver(perm, ws); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{two, perm} {
		var s, e string
		if err := r.admin.QueryRow(context.Background(), `SELECT state, coalesce(last_error, '') FROM jobs WHERE id = $1`, id).Scan(&s, &e); err != nil || s != "dead" || strings.Contains(e, "PII") {
			t.Fatalf("row %v: %s %q %v", id, s, e, err)
		}
	}
	future := newJob(t, r.admin, &ws, jobSpec{runAt: time.Now().Add(time.Hour)})
	if err := r.deliver(future, ws); !errors.Is(err, queue.ErrNotReady) {
		t.Fatalf("a job that is not due must come back: %v", err)
	}
	if err := r.deliver(uuid.New(), ws); err != nil || r.calls.Load() != 3 {
		t.Fatalf("calls %d: %v", r.calls.Load(), err)
	}
}

// The fence: a worker that lost its claim (lease expired, the job taken over) cannot settle the row while the new claimant still holds it, and its
// message is not acked; the new claimant's result stands.
func TestRunByIDStaleWorkerIsFenced(t *testing.T) {
	enter1, enter2, release1, release2 := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	r := newByIDRig(t, map[string]jobs.Func{"test.noop": func(_ context.Context, run jobs.Run) error {
		if run.Attempt == 1 {
			close(enter1)
			<-release1
			return nil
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
	r.clk.Advance(6 * time.Minute) // the 5 minute lease of the first claim is over
	go func() { second <- r.deliver(id, ws) }()
	<-enter2
	close(release1)
	if err := <-first; !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("the stale worker must see a lost claim: %v", err)
	}
	if s, a := stateOf(t, r.admin, id); s != "running" || a != 2 {
		t.Fatalf("the stale worker settled the row of the live claim: %s/%d", s, a)
	}
	close(release2)
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if s, a := stateOf(t, r.admin, id); s != "succeeded" || a != 2 {
		t.Fatalf("row %s/%d", s, a)
	}
}

// Fail closed: without the claim function for the system role nothing is claimed or run.
func TestRunByIDRefusedWithoutTheClaimFunction(t *testing.T) {
	r := newByIDRig(t, map[string]jobs.Func{"test.noop": func(context.Context, jobs.Run) error { return nil }})
	ws := uuid.New()
	id := newJob(t, r.admin, &ws, jobSpec{kind: "test.noop"})
	if _, err := r.admin.Exec(context.Background(), `REVOKE EXECUTE ON FUNCTION ops.claim_job_by_id(uuid, text, timestamptz, timestamptz) FROM draqen_system`); err != nil {
		t.Skipf("the admin role cannot change the grant: %v", err)
	}
	if err := r.deliver(id, ws); !errors.Is(err, queue.ErrRoleContract) || r.calls.Load() != 0 {
		t.Fatalf("got %v, %d calls", err, r.calls.Load())
	}
	if s, a := stateOf(t, r.admin, id); s != "queued" || a != 0 {
		t.Fatalf("row %s/%d", s, a)
	}
}
