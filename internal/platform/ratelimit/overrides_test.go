package ratelimit

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type fakeOv struct {
	mu    sync.Mutex
	rows  map[uuid.UUID][]Override
	mult  float64
	err   error
	calls int
	hook  func()
}

func (f *fakeOv) Overrides(_ context.Context, ws uuid.UUID) ([]Override, error) {
	f.mu.Lock()
	rows, err, hook := f.rows[ws], f.err, f.hook
	f.calls++
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return rows, err
}

func (f *fakeOv) Multiplier(context.Context, uuid.UUID) (float64, error) { return f.mult, nil }

func f64(v float64) *float64 { return &v }
func i64(v int64) *int64     { return &v }

func limitOf(t *testing.T, e *Engine, ws uuid.UUID) int64 {
	t.Helper()
	res, err := e.Admit(context.Background(), sub(ws), getRoute, 1)
	if err != nil {
		t.Fatal(err)
	}
	return res.RequestsLimit
}

func TestPlanMultiplierAndOverridesWin(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 5, rows: map[uuid.UUID][]Override{}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans, c.Overrides = ov, ov })
	if got := limitOf(t, e, wsA); got != 12500 {
		t.Fatalf("Enterprise x5: %d", got)
	}
	ov.rows[wsB] = []Override{{Kind: "workspace", Multiplier: f64(2)}}
	if got := limitOf(t, e, wsB); got != 5000 {
		t.Fatalf("workspace multiplier replaces the plan one: %d", got)
	}
	exp := t0.Add(-time.Second)
	ws3 := uuid.MustParse("00000000-0000-4000-8000-0000000000c3")
	ov.rows[ws3] = []Override{{Kind: "user", Subject: userU.String(), Requests: i64(77)}, {Kind: "workspace", Multiplier: f64(9), ExpiresAt: &exp}}
	if got := limitOf(t, e, ws3); got != 77 {
		t.Fatalf("user override is absolute and the expired row is ignored: %d", got)
	}
	ov.rows[wsA] = []Override{{Kind: "api_key", Subject: userU.String(), Requests: i64(1)}, {Kind: "oauth_grant", Requests: i64(1)}, {Kind: "user", Subject: "other", Requests: i64(1)}}
	e.Invalidate(wsA)
	if got := limitOf(t, e, wsA); got != 12500 {
		t.Fatalf("rows that do not match must not apply: %d", got)
	}
}

func TestOverrideCacheDroppedByInvalidateAndTTL(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans, c.Overrides = ov, ov })
	_ = limitOf(t, e, wsA)
	ov.rows[wsA] = []Override{{Kind: "user", Subject: userU.String(), Requests: i64(10)}}
	if got := limitOf(t, e, wsA); got != 2500 {
		t.Fatalf("cached until the event or TTL: %d", got)
	}
	e.Invalidate(wsA)
	if got := limitOf(t, e, wsA); got != 10 {
		t.Fatalf("rate_limit_override.set must take effect at once: %d", got)
	}
	ov.rows[wsA] = nil
	clk.Advance(31 * time.Second)
	if got := limitOf(t, e, wsA); got != 2500 {
		t.Fatalf("a removal cannot outlive the TTL: %d", got)
	}
	exp := clk.Now().Add(10 * time.Second)
	ov.rows[wsA] = []Override{{Kind: "user", Subject: userU.String(), Requests: i64(10), ExpiresAt: &exp}}
	e.Invalidate(wsA)
	_ = limitOf(t, e, wsA)
	clk.Advance(11 * time.Second)
	if got := limitOf(t, e, wsA); got != 2500 {
		t.Fatalf("an expired override is judged at read time: %d", got)
	}
}

func TestLoadStartedBeforeInvalidateIsNotCached(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{wsA: {{Kind: "user", Subject: userU.String(), Requests: i64(10)}}}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans, c.Overrides = ov, ov })
	ov.hook = func() {
		ov.hook = nil
		ov.mu.Lock()
		ov.rows[wsA] = nil
		ov.mu.Unlock()
		e.Invalidate(wsA)
	}
	if got := limitOf(t, e, wsA); got != 2500 {
		t.Fatalf("a stale load was used after the invalidation: %d", got)
	}
}

func TestOverrideReadErrorNeverLoosensAndIsNotCached(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1, err: errors.New("boom"), rows: map[uuid.UUID][]Override{wsA: {{Kind: "user", Subject: userU.String(), Requests: i64(99999)}}}}
	m := &counter{}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans, c.Overrides, c.Metrics = ov, ov, m })
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); code(err) != apperr.CodeServiceUnavailable || m.get("ratelimit.override_read_failed") == 0 {
		t.Fatalf("a failed restriction read must deny: %v", err)
	}
	ov.err = nil
	if got := limitOf(t, e, wsA); got != 99999 {
		t.Fatalf("failure must not be cached: %d", got)
	}
}

func TestEndpointLimitAddsHeadersAndDenies(t *testing.T) {
	clk := clock.Fake(t0)
	ov := &fakeOv{mult: 1, rows: map[uuid.UUID][]Override{wsA: {{Kind: "workspace", Endpoints: map[string]int64{"GET /v1/things": 2}}}}}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Plans, c.Overrides = ov, ov })
	res, err := e.Admit(context.Background(), sub(wsA), getRoute, 1)
	if err != nil || res.Endpoint == nil || res.Endpoint.Limit != 2 || res.Endpoint.Remaining != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	_, _ = e.Admit(context.Background(), sub(wsA), getRoute, 1)
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); code(err) != "ratelimited" {
		t.Fatal(err)
	}
	if res, _ := e.Admit(context.Background(), sub(wsA), getRoute, 1); res.RequestsRemaining != 2498 {
		t.Fatalf("a denied request is not charged to requests either: %d", res.RequestsRemaining)
	}
}

func TestAggregateBucketCapsAllUsersOfAWorkspace(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Aggregate = Limits{Requests: 3} })
	for i := 0; i < 4; i++ {
		s := Subject{Kind: "user", ID: uuid.NewString(), Workspace: wsA}
		if _, err := e.Admit(context.Background(), s, getRoute, 1); (err != nil) != (i == 3) {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if _, err := e.Admit(context.Background(), Subject{Kind: "user", ID: "z", Workspace: wsB}, getRoute, 1); err != nil {
		t.Fatalf("another workspace has its own aggregate: %v", err)
	}
}
