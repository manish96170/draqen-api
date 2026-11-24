package ratelimit

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

func TestBucketOfWorkspaceBInvisibleToWorkspaceA(t *testing.T) {
	clk := clock.Fake(t0)
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {5, 0}} })
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, err := e.Admit(ctx, sub(wsB), getRoute, 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Admit(ctx, sub(wsB), getRoute, 1); err == nil {
		t.Fatal("B must be full")
	}
	res, err := e.Admit(ctx, sub(wsA), getRoute, 1)
	if err != nil || res.RequestsRemaining != 4 {
		t.Fatalf("A shares nothing with B: %+v %v", res, err)
	}
	for _, ws := range []uuid.UUID{wsA, wsB} {
		want := tenantcache.MustKey(ws, "ratelimit", "user", userU.String(), "requests")
		if _, ok := e.buckets[want]; !ok {
			t.Fatalf("bucket of %s is not stored under tenantcache.Key", ws)
		}
	}
	for k := range e.buckets {
		if tenantcache.IsErrorKey(k) {
			t.Fatalf("error key %q", k)
		}
	}
}

func TestStoreKeysCarryWorkspace(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	e := newEngine(t, clk, st, nil)
	_, _ = e.Admit(context.Background(), sub(wsA), getRoute, 1)
	_, _ = e.Admit(context.Background(), sub(wsB), getRoute, 1)
	if err := e.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	seen := map[uuid.UUID]bool{}
	for k := range st.lvl {
		seen[k.Workspace] = true
	}
	if !seen[wsA] || !seen[wsB] || len(seen) != 2 {
		t.Fatalf("%v", seen)
	}
}

func TestIPBucketsAreGlobalScopeAndInjectiveKeys(t *testing.T) {
	a := BucketKey{Kind: "ip", ID: "1.2.3.4:x", Dim: "requests"}.local()
	b := BucketKey{Kind: "ip", ID: "1.2.3.4", Dim: "x:requests"}.local()
	if a == b || !strings.HasPrefix(a, "g:") || strings.HasPrefix(a, "t:") {
		t.Fatalf("%q %q", a, b)
	}
}
