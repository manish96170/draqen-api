package customers

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestEffectiveMode(t *testing.T) {
	own, org := "own", "org"
	for _, c := range []struct {
		cust *string
		ws   string
		has  bool
		want string
	}{{nil, "", true, "org"}, {nil, "own", true, "own"}, {&org, "own", true, "org"}, {&own, "org", true, "own"}, {&org, "org", false, "own"}, {nil, "bogus", true, "org"}} {
		if got := EffectiveMode(c.cust, c.ws, c.has); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestScopeCacheKeyTTLAndTenants(t *testing.T) {
	fc := clock.Fake(time.Unix(1000, 0))
	c := &MemScopeCache{Clock: fc}
	wsA, wsB, cu := uuid.New(), uuid.New(), uuid.New()
	c.Put(wsA, cu, CustomerScope{Mode: "own", Version: 3})
	if _, ok := c.Get(wsB, cu, 3, ""); ok {
		t.Fatal("another workspace read the entry")
	}
	if _, ok := c.Get(wsA, cu, 4, ""); ok {
		t.Fatal("a newer version read the old entry")
	}
	if sc, ok := c.Get(wsA, cu, 3, ""); !ok || sc.Mode != "own" {
		t.Fatal("miss")
	}
	fc.Advance(ScopeTTL)
	if _, ok := c.Get(wsA, cu, 3, ""); ok {
		t.Fatal("entry outlived the TTL")
	}
	c.Put(wsA, cu, CustomerScope{Version: 1})
	c.Put(wsB, cu, CustomerScope{Version: 1})
	c.Invalidate(wsA, cu)
	if _, ok := c.Get(wsA, cu, 1, ""); ok {
		t.Fatal("invalidate kept the entry")
	}
	if _, ok := c.Get(wsB, cu, 1, ""); !ok {
		t.Fatal("invalidate hit another workspace")
	}
	c.InvalidateWorkspace(wsB)
	if _, ok := c.Get(wsB, cu, 1, ""); ok {
		t.Fatal("workspace invalidate kept the entry")
	}
}

func TestScopeCacheKeyHoldsWorkspaceMode(t *testing.T) {
	c := &MemScopeCache{Clock: clock.Fake(time.Unix(1000, 0))}
	ws, cu := uuid.New(), uuid.New()
	c.Put(ws, cu, CustomerScope{Mode: "org", Version: 2, WorkspaceMode: "org"})
	if _, ok := c.Get(ws, cu, 2, "own"); ok {
		t.Fatal("a workspace mode flip read the old entry")
	}
	if _, ok := c.Get(ws, cu, 2, "org"); !ok {
		t.Fatal("miss")
	}
}

func TestScopeCacheTrimsExpiredOnPut(t *testing.T) {
	fc := clock.Fake(time.Unix(1000, 0))
	c := &MemScopeCache{Clock: fc}
	ws := uuid.New()
	for i := 0; i < 50; i++ {
		c.Put(ws, uuid.New(), CustomerScope{Version: 1})
	}
	fc.Advance(2 * ScopeTTL)
	c.Put(ws, uuid.New(), CustomerScope{Version: 1})
	if len(c.m) != 1 {
		t.Fatalf("%d entries kept", len(c.m))
	}
}
