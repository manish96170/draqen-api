package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

func TestStoreOutageFailOpenThenHalfLimits(t *testing.T) {
	clk := clock.Fake(t0)
	st, m := newMem(clk), &counter{}
	e := newEngine(t, clk, st, func(c *Config) {
		c.Metrics = m
		c.Defaults = map[SubjectKind]Limits{"user": {100, 0}}
	})
	ctx := context.Background()
	for i := 0; i < 60; i++ {
		_, _ = e.Admit(ctx, sub(wsA), getRoute, 1)
	}
	st.down = true
	if err := e.Flush(ctx); err == nil {
		t.Fatal("flush must report the outage")
	}
	clk.Advance(30 * time.Second)
	if _, err := e.Admit(ctx, sub(wsA), getRoute, 1); err != nil || m.get("ratelimit.store_failopen") == 0 {
		t.Fatalf("within 60 s authenticated traffic fails open with a metric: %v %d", err, m.get("ratelimit.store_failopen"))
	}
	clk.Advance(31 * time.Second)
	if _, err := e.Admit(ctx, sub(wsA), getRoute, 1); err == nil {
		t.Fatal("after 60 s the limit is 50 %: 62 admitted of 50")
	}
	st.down = false
	if err := e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Admit(ctx, sub(wsA), getRoute, 1); err != nil {
		t.Fatalf("recovered: %v", err)
	}
}

func TestStoreOutageFailsClosedForAllUnauthenticatedTraffic(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	e := newEngine(t, clk, st, nil)
	ctx := context.Background()
	_, _ = e.Admit(ctx, sub(wsA), getRoute, 1)
	st.down = true
	_ = e.Flush(ctx)
	ip := Subject{Kind: "ip", ID: "203.0.113.9"}
	post := &router.Route{Method: "POST", Pattern: "/v1/public/x"}
	if _, err := e.Admit(ctx, ip, post, 1); err == nil {
		t.Fatal("unauthenticated write must fail closed during the outage")
	}
	if _, err := e.Admit(ctx, ip, getRoute, 1); err == nil {
		t.Fatal("RULE-47: all unauthenticated traffic, reads included, fails closed during the outage")
	}
}

func TestAdmitReadsTheStoreOnlyOnFirstUse(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	e := newEngine(t, clk, st, func(c *Config) { c.FlushAfter = 1 })
	for i := 0; i < 50; i++ {
		_, _ = e.Admit(context.Background(), sub(wsA), getRoute, 1)
	}
	e.Settle(context.Background(), sub(wsA), 5, 1)
	if st.calls != 1 {
		t.Fatalf("the request path called the store %d times; want the single lease read", st.calls)
	}
}

func TestFlushFailureKeepsDeltasAndRetries(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	e := newEngine(t, clk, st, nil)
	ctx := context.Background()
	for i := 0; i < 7; i++ {
		_, _ = e.Admit(ctx, sub(wsA), getRoute, 1)
	}
	st.down = true
	_ = e.Flush(ctx)
	st.down = false
	if err := e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	for k, v := range st.lvl {
		if k.Dim == "requests" && (v.Level < 6.99 || v.Level > 7.01) {
			t.Fatalf("level %v, want 7 (no lost or doubled delta)", v.Level)
		}
	}
}

func TestStartCloseLeavesNoGoroutineAndFlushes(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	e := newEngine(t, clk, st, func(c *Config) { c.FlushEvery = time.Hour })
	e.Start()
	_, _ = e.Admit(context.Background(), sub(wsA), getRoute, 1)
	if err := e.Close(context.Background()); err != nil || len(st.lvl) == 0 {
		t.Fatalf("close must flush: %v %d", err, len(st.lvl))
	}
	select {
	case <-e.done:
	default:
		t.Fatal("loop still running")
	}
}
