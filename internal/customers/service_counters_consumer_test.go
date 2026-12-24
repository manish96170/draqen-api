package customers

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

func TestConsumerEnqueuesOnePerCustomerKeyedByEventAndHealthOnBreach(t *testing.T) {
	r, h := &fakeEnq{}, &fakeEnq{}
	c := &CountersConsumer{Refresh: r, Health: h}
	e := envOf("issue_sla.breached", map[string]any{}, cid("a"))
	if err := c.Handle(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	want := cid("a").String() + "|" + e.ID.String()
	if !slices.Equal(r.jobs, []string{want}) || !slices.Equal(h.jobs, []string{want}) {
		t.Fatalf("%v %v", r.jobs, h.jobs)
	}
	r2 := &fakeEnq{}
	c2 := &CountersConsumer{Refresh: r2, Health: h}
	_ = c2.Handle(context.Background(), envOf("issue_sla.met", map[string]any{}, cid("a")))
	if len(h.jobs) != 1 || len(r2.jobs) != 1 {
		t.Fatalf("health only on breached: %v", h.jobs)
	}
}

func TestConsumerMergeLooksUpBothCustomers(t *testing.T) {
	r := &fakeEnq{}
	l := &fakeLookup{m: map[uuid.UUID]uuid.UUID{cid("s"): cid("a"), cid("t"): cid("b")}}
	c := &CountersConsumer{Refresh: r, Issues: l}
	e := envOf("issue.merged", map[string]any{"source_issue_id": cid("s"), "target_issue_id": cid("t")}, uuid.Nil)
	if err := c.Handle(context.Background(), e); err != nil || len(r.jobs) != 2 || len(l.asked) != 2 {
		t.Fatal(err, r.jobs, l.asked)
	}
}

func TestConsumerPropagatesEnqueueErrorForRedelivery(t *testing.T) {
	boom := errors.New("boom")
	c := &CountersConsumer{Refresh: &fakeEnq{err: boom}}
	if err := c.Handle(context.Background(), envOf("issue.deleted", map[string]any{}, cid("a"))); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}

func TestRefreshKeysDelayAndRaceKeysDiffer(t *testing.T) {
	ws, c := cid("ws"), cid("a")
	o := RefreshJobOpts(ws, c, "ev1")
	if o.DedupeKey != "customer.counters_refresh:"+ws.String()+":"+c.String()+":ev1" || o.GroupKey != "customer.counters_refresh:"+ws.String()+":"+c.String() || o.Delay != 5*time.Second {
		t.Fatalf("%+v", o)
	}
	k1, k2 := RefreshJobOpts(ws, c, "ev1").DedupeKey, RefreshJobOpts(ws, c, "ev1").DedupeKey
	if k1 != k2 {
		t.Fatal("a redelivery must produce the same key")
	}
	if RefreshJobOpts(ws, c, "ev2").DedupeKey == k1 {
		t.Fatal("a later event must get a DISTINCT key (a running refresh must not swallow it)")
	}
	if o.GroupKey != RefreshJobOpts(ws, c, "ev2").GroupKey {
		t.Fatal("same group per customer")
	}
}

func TestCommentWithoutIssueIDFallsBackToTheIssueTarget(t *testing.T) {
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	e := envOf("comment.created", map[string]any{"comment": map[string]any{"target_type": "issue", "target_id": cid("tgt"), "visibility": "external", "created_at": at}}, uuid.Nil)
	e.Entity = events.EntityRef{Type: "comment", ID: cid("cm")}
	tc, ok, _ := Extract(e)
	if !ok || !slices.Equal(tc.Issues, []uuid.UUID{cid("tgt")}) {
		t.Fatalf("%+v", tc)
	}
}

func TestActivityNeedsTransactionInfoAndFailsClosed(t *testing.T) {
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	r := &fakeEnq{}
	e := envOf("issue.created", map[string]any{"issue": map[string]any{"customer_id": cid("a"), "created_at": at}}, uuid.Nil)
	if err := (&CountersConsumer{Refresh: r}).Handle(context.Background(), e); !errors.Is(err, ErrBadCounters) {
		t.Fatalf("no tx info must fail: %v", err)
	}
}

func TestBreachWithoutHealthPortFailsClosed(t *testing.T) {
	c := &CountersConsumer{Refresh: &fakeEnq{}}
	if err := c.Handle(context.Background(), envOf("issue_sla.breached", map[string]any{}, cid("a"))); !errors.Is(err, ErrBadCounters) {
		t.Fatalf("%v", err)
	}
}

func TestCommentEnqueuesNoRefresh(t *testing.T) {
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	e := envOf("comment.created", map[string]any{"comment": map[string]any{"target_type": "issue", "visibility": "external", "issue_id": cid("issue"), "created_at": at}}, cid("a"))
	tc, ok, _ := Extract(e)
	if !ok || tc.Refresh {
		t.Fatalf("a comment changes no counter: %+v", tc)
	}
}
