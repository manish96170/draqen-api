package health

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type seqProber struct {
	mu    sync.Mutex
	calls int
	st    []db.Status
}

func (p *seqProber) Probe(context.Context) db.Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.calls
	if i >= len(p.st) {
		i = len(p.st) - 1
	}
	p.calls++
	return p.st[i]
}

func TestReadyCoalescesAndCachesBrieflyThenReprobes(t *testing.T) {
	p := &seqProber{st: []db.Status{{Mode: db.ModePG, Reachable: true}}}
	now := time.Unix(100, 0)
	h := Ready(p, func() time.Time { return now })
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = h(context.Background(), nil) }()
	}
	wg.Wait()
	_, _ = h(context.Background(), nil)
	if p.calls > 20 || p.calls < 1 {
		t.Fatalf("calls %d", p.calls)
	}
	before := p.calls
	_, _ = h(context.Background(), nil)
	if p.calls != before {
		t.Error("cache not used within ttl")
	}
	now = now.Add(2 * time.Second)
	_, _ = h(context.Background(), nil)
	if p.calls != before+1 {
		t.Errorf("no reprobe after ttl: %d", p.calls)
	}
}

func TestVersionRetriesSoonAfterAFailedProbe(t *testing.T) {
	p := &seqProber{st: []db.Status{{}, {Reachable: true, MigrationHead: map[string]string{"m": "7"}}}}
	now := time.Unix(0, 0)
	h := Version(Info{}, p, func() time.Time { return now })
	get := func() any {
		r, _ := h(context.Background(), nil)
		return r.Body.(versionBody).SchemaVersion
	}
	if get() != (*int64)(nil) {
		t.Fatal("expected nil")
	}
	now = now.Add(3 * time.Second)
	if v := get().(*int64); v == nil || *v != 7 {
		t.Errorf("not retried after the negative ttl: %v", v)
	}
}
