//go:build dbtest

package customers_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/customers"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// realEnq is the test adapter: the real jobs.EnqueueKind with the options of the design review, in a tenant transaction of its own.
type realEnq struct {
	h db.DB
}

func (e realEnq) Enqueue(ctx context.Context, ws, c uuid.UUID, trigger string) error {
	return e.h.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := jobs.EnqueueKind(ctx, tx, customers.RefreshKind, customers.RefreshPayload{CustomerID: c}, customers.RefreshJobOpts(ws, c, trigger))
		return err
	})
}

func (r *rig) refreshJobs(t *testing.T) int {
	t.Helper()
	return r.ownerInt(t, `SELECT count(*) FROM jobs WHERE workspace_id = $1 AND kind = 'customer.counters_refresh'`, r.ws)
}

func TestRealEnqueueRedeliveryMakesOneJobAndALaterEventAnother(t *testing.T) {
	r, c := counterRig(t, "jenq")
	e := realEnq{r.h}
	for i := 0; i < 3; i++ {
		if err := e.Enqueue(bg, r.ws, c, "ev1"); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.refreshJobs(t); n != 1 {
		t.Fatalf("redelivery made %d jobs", n)
	}
	if got := r.ownerStr(t, `SELECT idempotency_key || '|' || group_key || '|' || (run_at > now() + interval '1 second')::text FROM jobs WHERE workspace_id = $1 AND kind = 'customer.counters_refresh'`, r.ws); got !=
		customers.RefreshDedupeKey(r.ws, c, "ev1")+"|"+customers.RefreshGroupKey(r.ws, c)+"|true" {
		t.Fatal(got)
	}
	// the refresh of ev1 is RUNNING (snapshot taken); an event arriving now must still get its own job
	r.owner(t, `UPDATE jobs SET state = 'running' WHERE kind = 'customer.counters_refresh'`)
	if err := e.Enqueue(bg, r.ws, c, "ev2"); err != nil {
		t.Fatal(err)
	}
	if n := r.refreshJobs(t); n != 2 {
		t.Fatalf("a later event was swallowed by the running job: %d jobs", n)
	}
}

func TestRefreshHandlerThroughTheJobSignature(t *testing.T) {
	r, c := counterRig(t, "jsig")
	r.addIssue(t, 1, q(c), "started", "", "breached")
	var f jobs.Func = customers.RefreshJob{DB: r.h}.Run
	var g jobs.Func = customers.ReconcileJob{DB: r.h}.Run
	if err := f(bg, jobs.Run{Workspace: r.ws, Payload: []byte(`{"customer_id":"` + c.String() + `"}`)}); err != nil || r.pair(t, c) != "1/1" {
		t.Fatal(err)
	}
	if err := g(bg, jobs.Run{Workspace: r.ws}); err != nil || slices.Contains([]string{"x"}, "y") {
		t.Fatal(err)
	}
}

func TestCounterStatementOn50kIssues(t *testing.T) {
	r := newRig(t, "c50k", u05)
	c := r.create(t, "admin", customers.CreateInput{Name: "Big"})
	seedBig(t, r, c.ID().String())
	ctx := heavyCtx(t, r)
	var took []time.Duration
	for i := 0; i < 5; i++ {
		start := time.Now()
		err := r.h.WithTx(ctx, db.TxOptions{Workspace: r.ws, Timeout: heavyTx}, func(ctx context.Context, tx db.Tx) error {
			_, err := customers.RefreshCustomerTx(ctx, tx, r.ws, c.ID())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		took = append(took, time.Since(start))
	}
	slices.Sort(took)
	t.Logf("refresh of a 50k-issue customer as app role: min %v max %v (end-to-end lag <= 10 s p95 needs the relay and worker: not measurable here)", took[0], took[len(took)-1])
	if took[len(took)-1] > bigGuard {
		t.Errorf("max %v over the %v guard", took[len(took)-1], bigGuard)
	}
	if r.ownerInt(t, `SELECT open_issue_count FROM customers WHERE id = $1`, c.ID()) < 50000 {
		t.Fatal("counter not set")
	}
}

func TestConsumerBumpsActivityInTheDispatcherTransaction(t *testing.T) {
	r, c := counterRig(t, "cbump")
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	env := envFor(r.ws, "issue.created", map[string]any{"issue": map[string]any{"customer_id": c, "created_at": at}})
	enq := &countEnq{}
	err := r.h.WithTx(bg, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		return (&customers.CountersConsumer{Refresh: enq}).Handle(ctx, env)
	})
	if err != nil || enq.n != 1 {
		t.Fatal(err, enq.n)
	}
	if got := r.ownerStr(t, `SELECT to_char(last_activity_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') FROM customers WHERE id = $1`, c); got != "2026-03-01" {
		t.Fatal(got)
	}
}

type countEnq struct{ n int }

func (e *countEnq) Enqueue(context.Context, uuid.UUID, uuid.UUID, string) error { e.n++; return nil }

func TestCommentThroughTheConsumerBumpsActivityAndEnqueuesNoRefresh(t *testing.T) {
	r, c := counterRig(t, "ccomm")
	at := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	env := envFor(r.ws, "comment.created", map[string]any{"comment": map[string]any{"target_type": "issue", "visibility": "external", "issue_id": uuid.New(), "created_at": at}})
	env.Meta.Scope.CustomerID = c
	enq := &countEnq{}
	err := r.h.WithTx(bg, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error {
		return (&customers.CountersConsumer{Refresh: enq}).Handle(ctx, env)
	})
	if err != nil || enq.n != 0 {
		t.Fatal(err, "refresh jobs:", enq.n)
	}
	if got := r.ownerStr(t, `SELECT to_char(last_activity_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') FROM customers WHERE id = $1`, c); got != "2026-04-01" {
		t.Fatal(got)
	}
}
