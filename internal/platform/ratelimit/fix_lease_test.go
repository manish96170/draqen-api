package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func capOne(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {1, 0}} }

// B01: a restarted instance starts from the shared level, and an idle one learns the others' admits at its next flush.
func TestRestartedInstanceStartsFromSharedLevel(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	ctx := context.Background()
	a := newEngine(t, clk, st, capOne)
	_, _ = a.Admit(ctx, sub(wsA), getRoute, 1)
	if err := a.Close(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := newEngine(t, clk, st, capOne).Admit(ctx, sub(wsA), getRoute, 1); err == nil {
			t.Fatalf("restart %d admitted over an exhausted shared bucket", i)
		}
	}
}

func TestIdleInstanceSeesOthersAfterFlush(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	ctx := context.Background()
	mod := func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {10, 0}} }
	a, b := newEngine(t, clk, st, mod), newEngine(t, clk, st, mod)
	_, _ = a.Admit(ctx, sub(wsA), getRoute, 1)
	for i := 0; i < 9; i++ {
		_, _ = b.Admit(ctx, sub(wsA), getRoute, 1)
	}
	_ = b.Flush(ctx)
	_ = a.Flush(ctx)
	if _, err := a.Admit(ctx, sub(wsA), getRoute, 1); err == nil {
		t.Fatal("instance a never saw the 9 requests of b")
	}
}

// B01 + RULE-47: an unreadable lease starts the outage clock; the request fails open for 60 s, then at 50 %.
func TestLeaseReadFailureFollowsFailurePolicy(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	st.down = true
	m := &counter{}
	e := newEngine(t, clk, st, func(c *Config) { c.Metrics = m; c.Defaults = map[SubjectKind]Limits{"user": {100, 0}} })
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); err != nil || m.get("ratelimit.store_failopen") == 0 {
		t.Fatalf("%v", err)
	}
	clk.Advance(61 * time.Second)
	if res, _ := e.Admit(context.Background(), sub(wsA), getRoute, 1); res.RequestsLimit != 50 {
		t.Fatalf("after 60 s the limit is 50 %%: %d", res.RequestsLimit)
	}
}

// B07: a hung store is cut by the store deadline and counts as an outage.
func TestHungStoreIsBoundedAndStartsTheClock(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	st.hang = true
	e := newEngine(t, clk, st, func(c *Config) { c.StoreTimeout = 20 * time.Millisecond })
	done := make(chan struct{})
	go func() { _, _ = e.Admit(context.Background(), sub(wsA), getRoute, 1); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("a hung store blocked the request")
	}
	if !e.unhealthy() {
		t.Fatal("the timeout must start the outage clock")
	}
	if err := e.Flush(context.Background()); err == nil {
		t.Fatal("flush against a hung store must fail")
	}
}

func TestConfigRefusesUnsafeFailurePolicy(t *testing.T) {
	clk := clock.Fake(t0)
	base := Config{Clock: clk, Store: newMem(clk), Metrics: &counter{}}
	for name, mod := range map[string]func(*Config){
		"window over 60 s": func(c *Config) { c.FailOpenFor = 5 * time.Minute },
		"no metrics":       func(c *Config) { c.Metrics = nil },
		"huge default":     func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {1 << 62, 0}} },
		"bad endpoint":     func(c *Config) { c.EndpointLimits = map[string]int64{"GET /x": -1} },
	} {
		c := base
		mod(&c)
		if _, err := New(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := New(base); err != nil {
		t.Fatal(err)
	}
}

// B09: a full table of idle persisted buckets makes room; B03: the aggregate is on by default and counts users, not UI.
func TestAggregateDefaultCapsManyUsers(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), nil)
	denied := 0
	for i := 0; i < DefaultAggregateRequests+10; i++ {
		s := Subject{Kind: "user", ID: uuid.NewString(), Workspace: wsA}
		if _, err := e.Admit(context.Background(), s, getRoute, 1); err != nil {
			denied++
		}
	}
	if denied != 10 {
		t.Fatalf("denied %d, want 10 over the default aggregate", denied)
	}
	if _, err := e.Admit(context.Background(), Subject{Kind: "ui", ID: "u", Workspace: wsA}, getRoute, 1); err != nil {
		t.Fatalf("first-party UI traffic is not part of the credential aggregate: %v", err)
	}
	if _, err := newEngine(t, clk, newMem(clk), func(c *Config) { c.Aggregate = Limits{Requests: -1} }).
		Admit(context.Background(), Subject{Kind: "user", ID: "x", Workspace: wsA}, getRoute, 1); err != nil {
		t.Fatal(err)
	}
}
