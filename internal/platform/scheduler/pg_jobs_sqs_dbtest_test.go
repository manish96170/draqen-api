//go:build dbtest

package scheduler_test

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/scheduler"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// sqsRig is the SQS jobs path without SQS: tick-jobs publishes pointers into a slice, the worker handler resolves them through the claim function.
type sqsRig struct {
	admin *pgx.Conn
	d     db.DB
	clk   *testkit.Clock
	q     *queue.PG
	h     queue.Handler
	runs  atomic.Int32
	mu    sync.Mutex
	sent  []uuid.UUID
}

func newSQSRig(t *testing.T) *sqsRig {
	t.Helper()
	admin, sys := startPG(t)
	r := &sqsRig{admin: admin, d: openDB(t, sys), clk: testkit.NewClock(time.Now().UTC())}
	reg := jobs.NewRegistry()
	reg.Register("system.daily", func(context.Context, jobs.Run) error { r.runs.Add(1); return nil })
	reg.Seal()
	r.q = queue.NewPostgresWith(r.d, r.clk, queue.PGOpts{}, queue.PGConfig{ReapEvery: -1, WorkerID: "sqs"})
	r.h = jobs.NewPointerRunner(r.q, &jobs.Runner{Reg: reg, DB: r.d, Clock: r.clk})
	return r
}

func (r *sqsRig) publish(t *testing.T) []uuid.UUID {
	t.Helper()
	r.mu.Lock()
	r.sent = nil
	r.mu.Unlock()
	err := scheduler.Republish(context.Background(), r.d, func(_ context.Context, j scheduler.PendingJob) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.sent = append(r.sent, j.ID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return append([]uuid.UUID(nil), r.sent...)
}

// receive hands the handler the SQS message of a published pointer.
func (r *sqsRig) receive(id uuid.UUID) error {
	body, _ := json.Marshal(map[string]any{"v": 1, "job_id": id})
	return r.h(context.Background(), queue.Delivery{ID: "m", Message: queue.Message{Queue: "jobs-bulk", Payload: body}})
}

func (r *sqsRig) state(t *testing.T, id uuid.UUID) (state string, attempts int, dispatched bool) {
	t.Helper()
	if err := r.admin.QueryRow(context.Background(), `SELECT state, attempts, dispatched_at IS NOT NULL FROM jobs WHERE id = $1`, id).Scan(&state, &attempts, &dispatched); err != nil {
		t.Fatal(err)
	}
	return state, attempts, dispatched
}

func (r *sqsRig) insert(t *testing.T, ws *uuid.UUID, runAt string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	_, err := r.admin.Exec(context.Background(), `INSERT INTO jobs (id, workspace_id, queue, kind, payload, run_at, created_at) VALUES ($1, $2, 'jobs-bulk', 'system.daily', '{"x":1}', `+runAt+`, now() - interval '2 minutes')`, id, ws)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A delayed job is published by tick-jobs only once it is due, then exactly once, and the pointer runs it. Before this the republisher sent it early,
// the claim answered not_due, and the dispatched mark kept it from ever being sent again.
func TestDelayedJobIsPublishedWhenDueAndRuns(t *testing.T) {
	r := newSQSRig(t)
	ws := uuid.New()
	id := r.insert(t, &ws, `now() + interval '3 seconds'`)
	if got := r.publish(t); len(got) != 0 {
		t.Fatalf("a job that is not due was published: %v", got)
	}
	if _, _, d := r.state(t, id); d {
		t.Fatal("a job that is not due was marked dispatched")
	}
	time.Sleep(3500 * time.Millisecond)
	got := r.publish(t)
	if len(got) != 1 || got[0] != id || len(r.publish(t)) != 0 {
		t.Fatalf("the due job must be published exactly once: %v", got)
	}
	r.clk.Advance(10 * time.Second)
	if err := r.receive(id); err != nil || r.runs.Load() != 1 {
		t.Fatalf("run: %v, %d runs", err, r.runs.Load())
	}
	if s, a, _ := r.state(t, id); s != "succeeded" || a != 1 {
		t.Fatalf("row %s/%d", s, a)
	}
}

// A worker crashes holding its lease; the redelivered message finds the lease live and is acked as leased; the reaper re-queues the row and clears the
// dispatched mark; tick-jobs republishes it; the second run succeeds. The job runs to success exactly once overall.
func TestCrashedClaimIsReapedRepublishedAndRunsOnce(t *testing.T) {
	r := newSQSRig(t)
	ws := uuid.New()
	id := r.insert(t, &ws, `now() - interval '1 minute'`)
	if got := r.publish(t); len(got) != 1 {
		t.Fatalf("first publish: %v", got)
	}
	var claimed string
	err := r.d.WithTx(context.Background(), db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error { // the worker claims and dies
		now := r.clk.Now().UTC()
		return tx.QueryRow(ctx, `SELECT r_outcome FROM ops.claim_job_by_id($1, 'sqs', $2, $3)`, id, now, now.Add(queue.DefaultLease)).Scan(&claimed)
	})
	if err != nil || claimed != "claimed" {
		t.Fatalf("claim: %v %v", claimed, err)
	}
	// the visibility timeout is over, the lease is not (the worker clock stays put: the reaper stamps run_at with it and tick-jobs compares with the database clock)
	if err := r.receive(id); err != nil || r.runs.Load() != 0 {
		t.Fatalf("the redelivery must be acked as leased without running: %v, %d runs", err, r.runs.Load())
	}
	if got := r.publish(t); len(got) != 0 {
		t.Fatalf("a running job was republished: %v", got)
	}
	if _, err := r.admin.Exec(context.Background(), `UPDATE jobs SET locked_until = now() - interval '1 second' WHERE id = $1`, id); err != nil { // the lease is over
		t.Fatal(err)
	}
	if n, err := r.q.Reap(context.Background()); err != nil || n != 1 {
		t.Fatalf("reap: %d %v", n, err)
	}
	if s, _, d := r.state(t, id); s != "queued" || d {
		t.Fatalf("after the reaper: %s dispatched=%v, want queued and not dispatched", s, d)
	}
	got := r.publish(t)
	if len(got) != 1 || got[0] != id {
		t.Fatalf("the re-queued job must be republished: %v", got)
	}
	if err := r.receive(id); err != nil || r.runs.Load() != 1 {
		t.Fatalf("second run: %v, %d runs", err, r.runs.Load())
	}
	if err := r.receive(id); err != nil || r.runs.Load() != 1 {
		t.Fatalf("a duplicate of the finished job ran again: %v, %d runs", err, r.runs.Load())
	}
	if s, a, _ := r.state(t, id); s != "succeeded" || a != 2 {
		t.Fatalf("row %s/%d", s, a)
	}
}
