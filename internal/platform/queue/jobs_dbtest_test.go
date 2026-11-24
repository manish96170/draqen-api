//go:build dbtest

package queue_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func tenantCtx(ws uuid.UUID, depth int) context.Context {
	a := reqctx.Actor{WorkspaceID: ws, UserID: uuid.New(), MemberType: "customer", ActorType: "user"}
	ctx := reqctx.WithActor(context.Background(), a)
	return reqctx.WithMeta(ctx, &reqctx.Meta{Origin: reqctx.Origin{Type: "api"}, ChainID: uuid.New(), ChainDepth: depth, Cost: new(reqctx.Cost)})
}

func TestEnqueueRollsBackWithTheCallersTx(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	ws, boom := uuid.New(), errors.New("boom")
	ctx := tenantCtx(ws, 0)
	err := d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		if _, err := jobs.EnqueueKind(ctx, tx, "test.noop", map[string]any{"v": 1}, jobs.JobOpts{}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) || count(t, admin, "true") != 0 {
		t.Fatalf("a rolled-back Enqueue left a job (%v)", err)
	}
	var id1, id2 uuid.UUID
	err = d.WithTx(ctx, db.TxOptions{}, func(ctx context.Context, tx db.Tx) (err error) {
		if id1, err = jobs.EnqueueKind(ctx, tx, "test.noop", map[string]any{"v": 1}, jobs.JobOpts{DedupeKey: "d1", Priority: 2}); err != nil {
			return err
		}
		id2, err = jobs.EnqueueKind(ctx, tx, "test.noop", map[string]any{"v": 1}, jobs.JobOpts{DedupeKey: "d1"})
		return err
	})
	if err != nil || id1 != id2 || count(t, admin, "priority = 2 AND chain_depth = 0") != 1 {
		t.Fatalf("commit: %v ids %v %v", err, id1, id2)
	}
}

func TestEnqueueRefusals(t *testing.T) {
	_, app, sys := startPG(t)
	d := openDB(t, app, sys)
	ws := uuid.New()
	try := func(j jobs.Job) error {
		return d.WithTx(tenantCtx(ws, 0), db.TxOptions{}, func(ctx context.Context, tx db.Tx) error { _, err := jobs.Enqueue(ctx, tx, j); return err })
	}
	if err := try(jobs.Job{Kind: "no.such"}); !errors.Is(err, jobs.ErrUnknownKind) {
		t.Fatalf("unknown kind: %v", err)
	}
	if err := try(jobs.Job{Kind: "test.off"}); !errors.Is(err, jobs.ErrKindDisabled) {
		t.Fatalf("disabled kind: %v", err)
	}
	if err := try(jobs.Job{Kind: "test.noop", Workspace: uuid.New()}); !errors.Is(err, jobs.ErrBadJob) {
		t.Fatalf("foreign workspace: %v", err)
	}
	if err := try(jobs.Job{Kind: "test.noop", Priority: 10}); !errors.Is(err, jobs.ErrBadJob) {
		t.Fatalf("priority: %v", err)
	}
}

// RULE-23: the handler runs as an internal actor whatever the enqueuer was, with the chain depth of the enqueuer plus one.
func TestRunnerForJobContext(t *testing.T) {
	admin, app, sys := startPG(t)
	d := openDB(t, app, sys)
	ws := uuid.New()
	ctxIn := tenantCtx(ws, 2)
	parent := reqctx.MetaFrom(ctxIn)
	by, _ := reqctx.ActorFrom(ctxIn)
	err := d.WithTx(ctxIn, db.TxOptions{}, func(ctx context.Context, tx db.Tx) error {
		_, err := jobs.EnqueueKind(ctx, tx, "rules.run", map[string]any{"v": 1}, jobs.JobOpts{})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := jobs.NewRegistry()
	type seen struct {
		a   reqctx.Actor
		m   *reqctx.Meta
		run jobs.Run
	}
	got := make(chan seen, 1)
	reg.Register("rules.run", func(ctx context.Context, r jobs.Run) error {
		a, _ := reqctx.ActorFrom(ctx)
		got <- seen{a, reqctx.MetaFrom(ctx), r}
		r.Heartbeat()
		r.Progress(1, 2)
		return nil
	})
	reg.Seal()
	clk := newClock()
	clk.Advance(time.Minute) // Enqueue stamps run_at from the system clock
	run := &jobs.Runner{Reg: reg, DB: d, Clock: clk}
	q := queue.NewPostgresWith(d, clk, queue.PGOpts{IdleBackoff: 5 * time.Millisecond}, queue.PGConfig{ReapEvery: -1})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go q.Subscribe(ctx, "jobs-bulk", run.Handle, queue.SubOpts{})
	s := <-got
	if s.a.MemberType != "internal" || s.a.ActorType != "rule" || s.a.WorkspaceID != ws || s.a.UserID != by.UserID {
		t.Fatalf("actor %+v", s.a)
	}
	if s.m.ChainDepth != 3 || s.m.ChainID != parent.ChainID || s.m.Origin.Type != "rule" {
		t.Fatalf("meta depth %d chain %v origin %v", s.m.ChainDepth, s.m.ChainID, s.m.Origin)
	}
	if s.run.Attempt != 1 || s.run.Workspace != ws {
		t.Fatalf("run %+v", s.run)
	}
	eventually(t, "succeeded", func() bool { return count(t, admin, "state = 'succeeded'") == 1 })
}

func TestRunnerFailsClosedOnDisabledAndUnregistered(t *testing.T) {
	_, app, sys := startPG(t)
	d := openDB(t, app, sys)
	reg := jobs.NewRegistry()
	called := false
	reg.Register("test.off", func(context.Context, jobs.Run) error { called = true; return nil })
	open := &jobs.Runner{Reg: reg, DB: d, Clock: newClock()}
	if err := open.Handle(context.Background(), queue.Delivery{Message: queue.Message{Kind: "test.off"}, ID: uuid.NewString()}); !errors.Is(err, jobs.ErrRegistryOpen) {
		t.Fatalf("an unsealed registry served a job: %v", err)
	}
	reg.Seal()
	run := &jobs.Runner{Reg: reg, DB: d, Clock: newClock()}
	if err := run.Handle(context.Background(), queue.Delivery{Message: queue.Message{Kind: "test.off"}, ID: uuid.NewString()}); !errors.Is(err, jobs.ErrKindDisabled) || called {
		t.Fatalf("disabled kind ran: %v", err)
	}
	if err := run.Handle(context.Background(), queue.Delivery{Message: queue.Message{Kind: "test.noop"}}); !errors.Is(err, jobs.ErrNoHandler) {
		t.Fatalf("unregistered kind: %v", err)
	}
}

func jobCatalogue(typ string) (events.CatEvent, bool) {
	switch typ {
	case "job.started", "job.completed", "job.failed", "system.dlq_message_received":
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "N", Ordering: "J"}, true
	}
	return events.CatEvent{}, false
}
