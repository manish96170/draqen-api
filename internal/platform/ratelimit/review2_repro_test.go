package ratelimit

import (
	"context"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"sync"
	"testing"
)

func TestR2IndependentColdInstancesOvershoot(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	ctx := context.Background()
	mod := func(c *Config) {
		c.Defaults = map[SubjectKind]Limits{"user": {100, 0}}
		c.Aggregate = Limits{Requests: -1}
		c.FlushAfter = 25
	}
	a, b := newEngine(t, clk, st, mod), newEngine(t, clk, st, mod)
	admitted := 0
	for _, e := range []*Engine{a, b} {
		for i := 0; i < 100; i++ {
			if _, err := e.Admit(ctx, sub(wsA), getRoute, 1); err == nil {
				admitted++
			}
		}
	}
	if admitted > 150 {
		t.Fatalf("admitted %d without flushing against shared capacity 100 (claimed bound 100+2*25=150)", admitted)
	}
}

type r2Source struct {
	mu      sync.Mutex
	calls   int
	started chan struct{}
	release chan struct{}
}

func (s *r2Source) Overrides(ctx context.Context, ws uuid.UUID) ([]Override, error) {
	s.mu.Lock()
	s.calls++
	n := s.calls
	s.mu.Unlock()
	if n == 1 {
		close(s.started)
		<-s.release
		return nil, nil
	}
	return []Override{{Kind: "user", Subject: userU.String(), Requests: i64(1)}}, nil
}
func TestR2InvalidateConcurrentLoads(t *testing.T) {
	clk := clock.Fake(t0)
	src := &r2Source{started: make(chan struct{}), release: make(chan struct{})}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.Overrides = src })
	result := make(chan int64, 1)
	go func() {
		c, err := e.loadOverrides(context.Background(), wsA, t0)
		if err != nil {
			result <- -1
			return
		}
		if len(c.ovs) == 0 {
			result <- 2500
		} else {
			result <- *c.ovs[0].Requests
		}
	}()
	<-src.started
	e.Invalidate(wsA)
	c, err := e.loadOverrides(context.Background(), wsA, t0)
	if err != nil || len(c.ovs) == 0 {
		t.Fatal("new read failed")
	}
	close(src.release)
	got := <-result
	if got != 1 {
		t.Fatalf("pre-invalidation load returned stale limit %d after newer load reset stale flag", got)
	}
	c, err = e.loadOverrides(context.Background(), wsA, t0)
	if err != nil || len(c.ovs) == 0 {
		t.Fatal("stale cache replaced fresh result")
	}
}

func TestR2EvictionDropsDimensionDuringAdmission(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	e := newEngine(t, clk, st, func(c *Config) {
		c.MaxBuckets = 1
		c.Defaults = map[SubjectKind]Limits{"user": {1, 0}}
		c.Aggregate = Limits{Requests: 100}
	})
	if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 1); err != nil {
		t.Fatal(err)
	}
	if err := e.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	k := BucketKey{wsA, "user", userU.String(), "requests"}
	if st.lvl[k].Level != 1 {
		t.Fatalf("successful admission lost its user delta: persisted level %v", st.lvl[k].Level)
	}
}
