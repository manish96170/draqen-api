package ratelimit

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"testing"
	"time"
)

func TestReviewFreshInstanceMustRespectPersistedBucket(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	ctx := context.Background()
	mod := func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {1, 0}} }
	a := newEngine(t, clk, st, mod)
	if _, err := a.Admit(ctx, sub(wsA), getRoute, 1); err != nil {
		t.Fatal(err)
	}
	if err := a.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	b := newEngine(t, clk, st, mod)
	if _, err := b.Admit(ctx, sub(wsA), getRoute, 1); err == nil {
		t.Fatal("fresh instance admitted after shared bucket exhausted")
	}
}

func TestReviewExpiredPersistedBucketsFreeCapacity(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	e := newEngine(t, clk, st, func(c *Config) { c.MaxBuckets = 1; c.Defaults = map[SubjectKind]Limits{"user": {1, 0}} })
	_, _ = e.Admit(context.Background(), sub(wsA), getRoute, 1)
	_ = e.Flush(context.Background())
	clk.Advance(2 * time.Hour)
	_ = e.Flush(context.Background())
	if _, err := e.Admit(context.Background(), Subject{Kind: "user", ID: "other", Workspace: wsA}, getRoute, 1); err != nil {
		t.Fatal("idle persisted bucket prevents new subject after expiry:", err)
	}
}

func TestReviewEndpointDefaultsAreEnforced(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), nil)
	r := &router.Route{Method: "POST", Pattern: "/v1/issues/batch-update"}
	for i := 0; i < 301; i++ {
		_, err := e.Admit(context.Background(), sub(wsA), r, 1)
		if i == 300 && err == nil {
			t.Fatal("301st batch-update admitted; RULE-46 default is 300 per hour")
		}
	}
}

func TestReviewRetryAfterAllDimensions(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), nil)
	s := sub(wsA)
	a := BucketKey{s.Workspace, s.Kind, s.ID, "requests"}
	b := BucketKey{s.Workspace, s.Kind, s.ID, "endpoint:GET /v1/things"}
	e.getLocked(a, 10, t0).level = 10
	e.getLocked(b, 1, t0).level = 1
	_, _, delay := e.run(s, []dim{{a, 1, 10, true}, {b, 1, 1, true}}, t0, true)
	if delay != time.Hour {
		t.Fatalf("retry %v; must wait 1h for endpoint too", delay)
	}
}

func TestReviewBackwardsClockDoesNotRefillTwice(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {2, 0}} })
	ctx := context.Background()
	_, _ = e.Admit(ctx, sub(wsA), getRoute, 1)
	clk.Set(t0.Add(-time.Hour))
	_, _ = e.Admit(ctx, sub(wsA), getRoute, 1)
	clk.Set(t0)
	if _, err := e.Admit(ctx, sub(wsA), getRoute, 1); err == nil {
		t.Fatal("clock reversal re-leaked already-accounted time and refilled bucket")
	}
}

func TestReviewOverrideFailureMustNotRelaxLowerOverride(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1, err: errors.New("unavailable"), rows: map[uuid.UUID][]Override{wsA: {{Kind: "user", Subject: userU.String(), Requests: i64(1)}}}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Overrides = ov })
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); err == nil {
		t.Fatal("override read failed but request admitted against default 2500 rather than lower override")
	}
}

func TestReviewUnauthenticatedReadsFailClosedDuringOutage(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	st.down = true
	e := newEngine(t, clk, st, nil)
	_, _ = e.Admit(context.Background(), sub(wsA), getRoute, 1)
	_ = e.Flush(context.Background())
	if _, err := e.Admit(context.Background(), Subject{Kind: "ip", ID: "203.0.113.3"}, getRoute, 1); err == nil {
		t.Fatal("unauthenticated GET admitted during store outage")
	}
}
