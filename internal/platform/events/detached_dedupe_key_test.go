package events

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/tenantcache"
)

// The dedupe state holds no package-level tenant map: every key comes from tenantcache.Key, so one workspace never suppresses another's event.
func TestDetachedDedupeKeysAreTenantScoped(t *testing.T) {
	resetDedupe(t)
	f := &fakeDB{}
	e := evt("issue.created", newID())
	_ = EmitDetached(ctxFor(ws1, deps()), f, e)
	_ = EmitDetached(ctxFor(ws2, deps()), f, e)
	if f.calls != 2 {
		t.Fatalf("%d transactions, want one per workspace", f.calls)
	}
	s := dedupeSets()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.seen {
		if !strings.HasPrefix(k, tenantcache.Prefix+":") || tenantcache.IsErrorKey(k) {
			t.Fatalf("dedupe key %q is not a tenantcache key", k)
		}
	}
	if len(s.seen) != 2 {
		t.Fatalf("%d entries, want 2", len(s.seen))
	}
}
