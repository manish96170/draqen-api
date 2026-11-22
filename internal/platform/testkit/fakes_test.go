package testkit

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/settings"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

var reqActor = reqctx.Actor{}

func TestConcurrentFakesAreRaceFree(t *testing.T) {
	var (
		r  Router
		q  Queue
		j  Jobs
		u  Usage
		wg sync.WaitGroup
	)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.Handle(uuid.NewString(), func(context.Context, *router.Request) (*router.Response, error) { return nil, nil })
			_ = q.Publish(ctx, queue.Message{Queue: "q"})
			j.Register(uuid.NewString(), func(context.Context, jobs.Run) error { return nil })
			u.Add(ctx, ws, "m", "d", 1)
			_ = q.Published()
		}()
	}
	wg.Wait()
	if len(q.Published()) != 50 || u.Used(ctx, ws, "m", "d") != 50 {
		t.Fatal("lost updates")
	}
}

func TestUsageIsolatesWorkspaces(t *testing.T) {
	var u Usage
	other := uuid.New()
	u.Add(ctx, ws, "m", "d", 3)
	u.Gauge(ctx, other, "g", 7)
	if u.Used(ctx, other, "m", "d") != 0 || u.Used(ctx, ws, "g", "") != 0 || u.Used(ctx, other, "g", "") != 7 {
		t.Fatal("workspaces share counters")
	}
}

func TestSettingsRegistryOrderIsDeterministic(t *testing.T) {
	r := &SettingsRegistry{Defs: map[settings.Key]*settings.Def{}}
	for _, k := range []settings.Key{"c", "a", "d", "b"} {
		r.Defs[k] = &settings.Def{Key: k}
	}
	for i := 0; i < 20; i++ {
		all := r.All()
		for n, want := range []settings.Key{"a", "b", "c", "d"} {
			if all[n].Key != want {
				t.Fatalf("order %v", all[n].Key)
			}
		}
	}
}

func TestAuthorizerDecisionsAgree(t *testing.T) {
	var a Authorizer
	a.DenyAtoms("issue.delete")
	d, _ := a.Can(ctx, reqActor, "issue.delete", authz.Scope{})
	p, _ := a.Plan(ctx, reqActor, "issue.delete")
	x, _ := a.Explain(ctx, reqActor, "issue.delete", authz.Scope{})
	_, deny := p.Trivial()
	if d.Allow || !deny || x.Decision.Allow {
		t.Fatal("Can, Plan and Explain disagree")
	}
	if c := code(t, a.Require(ctx, reqActor, "issue.delete", authz.Scope{}, true)); c != apperr.CodeNotFound {
		t.Fatalf("hide -> %v", c)
	}
	if c := code(t, a.Require(ctx, reqActor, "issue.delete", authz.Scope{}, false)); c != apperr.CodeForbidden {
		t.Fatalf("no hide -> %v", c)
	}
	if a.Require(ctx, reqActor, "issue.read", authz.Scope{}, false) != nil {
		t.Fatal("allowed atom denied")
	}
}

func TestComposerFailsClosedByDefault(t *testing.T) {
	c, _ := (&Composer{}).Compose(ctx, &Tx{}, visibility.Request{})
	if !c.DenyAll {
		t.Fatal("zero Composer must deny")
	}
	c, _ = (&Composer{Where: Fragment("t.workspace_id = 1")}).Compose(ctx, &Tx{}, visibility.Request{})
	if c.DenyAll {
		t.Fatal("supplied predicate must be used")
	}
}

func TestDBBatchAndCancellation(t *testing.T) {
	var d DB
	if _, err := (&Tx{}).SendBatch(ctx, nil).Exec(); err == nil {
		t.Fatal("batch must report errNoSQL, not panic")
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	hooked := false
	err := d.WithTx(c, db.TxOptions{}, func(context.Context, db.Tx) error { hooked = true; return nil })
	if err == nil || hooked || d.Read(c, func(context.Context, db.Querier) error { return nil }) == nil {
		t.Fatal("canceled context must stop tx and read")
	}
}

func TestQueueSubscribeDeliversThenBlocksUntilCancel(t *testing.T) {
	var q Queue
	_ = q.Publish(ctx, queue.Message{Queue: "a"}, queue.Message{Queue: "b"})
	c, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	got := 0
	err := q.Subscribe(c, "a", func(context.Context, queue.Delivery) error { got++; return nil }, queue.SubOpts{})
	if err == nil || got != 1 || q.Acks != 1 {
		t.Fatalf("err=%v got=%d acks=%d", err, got, q.Acks)
	}
}

func TestSQSPartialFailure(t *testing.T) {
	s := &SQS{Reject: map[string]bool{"2": true}}
	res, err := s.SendBatch(ctx, "u", []queue.BatchEntry{{ID: "1"}, {ID: "2"}, {ID: "3", GroupID: "g"}})
	if err != nil || len(res.Failed) != 1 || res.Failed[0].ID != "2" || len(s.Sent()) != 2 {
		t.Fatalf("%v %v", res, err)
	}
}

func TestEmitterLockOrder(t *testing.T) {
	var e Emitter
	_ = e.Emit(ctx, events.Event{Audit: &events.AuditRow{}})
	_ = e.AuditOnly(ctx, events.AuditRow{})
	if err := e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{"audit", "stage", "audit", "sync_id", "rows"}
	got := e.Steps()
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("steps %v", got)
		}
	}
	if id, ok := e.SyncID(); !ok || id != 1 {
		t.Fatal("not sealed")
	}
	if e.Emit(ctx, events.Event{}) != events.ErrSealed || e.AuditOnly(ctx, events.AuditRow{}) != events.ErrSealed {
		t.Fatal("audit after sync_id must fail")
	}
}
