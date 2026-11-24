package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestR2UserOverrideCannotScaleAggregate(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{wsA: {{Kind: "user", Subject: userU.String(), Multiplier: f64(10)}}}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Overrides = ov; c.Aggregate = Limits{Requests: 2} })
	for i := 0; i < 3; i++ {
		if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); i == 2 && err == nil {
			t.Fatal("user-specific multiplier expanded workspace aggregate from 2 to 20")
		}
	}
}

func TestR2ZeroKeyIDBypassesKeyOverride(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{wsA: {{Kind: "api_key", Subject: "k", Requests: i64(1)}}}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Overrides = ov })
	s := sub(wsA)
	for i := 0; i < 2; i++ {
		if _, err := e.Admit(context.Background(), s, getRoute, 1); i == 1 && err == nil {
			t.Fatal("missing KeyID silently bypassed key override")
		}
	}
}

func TestR2KeyOverrideSplitsUserQuota(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{wsA: {{Kind: "api_key", Subject: "k1", Requests: i64(1)}}}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) {
		c.Overrides = ov
		c.Aggregate = Limits{Requests: -1}
		c.Defaults = map[SubjectKind]Limits{"user": {2, 0}}
	})
	a, b := sub(wsA), sub(wsA)
	a.KeyID = "k1"
	b.KeyID = "k2"
	for i, s := range []Subject{a, b, b} {
		_, err := e.Admit(context.Background(), s, getRoute, 1)
		if i < 2 && err != nil {
			t.Fatal(err)
		}
		if i == 2 && err == nil {
			t.Fatal("three requests admitted across two keys despite user capacity two")
		}
	}
}

func TestR2EndpointLimitsPerCredential(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.EndpointLimits = map[string]int64{"GET /v1/things": 1} })
	a, b := sub(wsA), sub(wsA)
	a.KeyID = "k1"
	b.KeyID = "k2"
	if _, err := e.Admit(context.Background(), a, getRoute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Admit(context.Background(), b, getRoute, 1); err != nil {
		t.Fatalf("different credential shares the first one's endpoint quota: %v", err)
	}
}

func TestR2StoreClockRollback(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	ctx := context.Background()
	k := BucketKey{wsA, "user", "u", "requests"}
	_, _ = st.Merge(ctx, []Delta{{Key: k, Cost: 1, Capacity: 2, Batch: "one"}})
	clk.Set(t0.Add(-time.Hour))
	r, _ := st.Merge(ctx, []Delta{{Key: k, Cost: 0, Capacity: 2}})
	if r[0].Level != 1 {
		t.Fatalf("store time reversal increased level to %v", r[0].Level)
	}
}

func TestR2CloseDrainsPendingAfterRetry(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	ctx := context.Background()
	e := newEngine(t, clk, st, func(c *Config) { c.Aggregate = Limits{Requests: -1} })
	if _, err := e.Admit(ctx, sub(wsA), getRoute, 1); err != nil {
		t.Fatal(err)
	}
	st.ackLost = true
	if err := e.Flush(ctx); err == nil {
		t.Fatal("expected lost ack")
	}
	if _, err := e.Admit(ctx, sub(wsA), getRoute, 1); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(ctx); err != nil {
		t.Fatal(err)
	}
	k := BucketKey{wsA, "user", userU.String(), "requests"}
	if got := st.lvl[k].Level; got != 2 {
		t.Fatalf("Close returned success after storing %v of 2 requests", got)
	}
}
