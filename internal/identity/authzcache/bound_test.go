package authzcache

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCacheIsBounded(t *testing.T) {
	r := newRig(t, func(c *Config) { c.MaxWorkspaces = 1 })
	for _, ws := range []uuid.UUID{wsA, wsB, wsA} {
		if _, err := r.l.Workspace(r.ctx(ws), r.q, ws); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.l.wsC.size(); n != 1 {
		t.Errorf("size %d, want 1", n)
	}
	if r.q.count("roles") != 3 || r.rec.get(KindWorkspace, OpEvict) != 2 {
		t.Errorf("roles reads %d, evictions %d", r.q.count("roles"), r.rec.get(KindWorkspace, OpEvict))
	}
}

func TestEntriesExpireAfterTheTTL(t *testing.T) {
	r := newRig(t, nil)
	_, _ = r.l.Workspace(r.ctx(wsA), r.q, wsA)
	r.clk.Advance(59 * time.Second)
	_, _ = r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if r.q.count("roles") != 1 {
		t.Fatal("rebuilt before the TTL")
	}
	r.clk.Advance(2 * time.Second)
	_, _ = r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if r.q.count("roles") != 2 {
		t.Errorf("roles reads %d, want 2 after the hard cap", r.q.count("roles"))
	}
	l, _ := New(Config{Clock: r.clk, TTL: time.Hour})
	if l.ttl != 60*time.Second {
		t.Errorf("TTL %v: never above authz.MaxTTL", l.ttl)
	}
}

func TestBumpDuringTheBuildIsRetried(t *testing.T) {
	r := newRig(t, nil)
	var once sync.Once
	r.q.hook = func(label string, ws uuid.UUID) {
		if label == "cells" {
			once.Do(func() { r.bump(ws, 1, 0) })
		}
	}
	s, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if err != nil || s.RolesEpoch != 6 {
		t.Fatalf("epoch %d err %v, want 6", s.RolesEpoch, err)
	}
	if r.q.count("roles") != 2 || r.rec.get(KindWorkspace, OpRaced) != 1 {
		t.Errorf("roles reads %d, raced %d", r.q.count("roles"), r.rec.get(KindWorkspace, OpRaced))
	}
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsA); err != nil || r.q.count("roles") != 2 {
		t.Error("the retried snapshot is cached under the new epoch")
	}
}

func TestEndlessBumpsFailClosed(t *testing.T) {
	r := newRig(t, nil)
	r.q.hook = func(label string, ws uuid.UUID) {
		if label == "cells" {
			r.bump(ws, 1, 0)
		}
	}
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsA); !errors.Is(err, ErrEpochRaced) {
		t.Fatalf("got %v, want ErrEpochRaced", err)
	}
	if r.l.wsC.size() != 0 {
		t.Error("a raced build was cached")
	}
}

func TestInvalidateDropsAndDiscardsLoadsInFlight(t *testing.T) {
	r := newRig(t, nil)
	_, _ = r.l.Workspace(r.ctx(wsA), r.q, wsA)
	r.l.Invalidate(wsA)
	_, _ = r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if r.q.count("roles") != 2 {
		t.Fatalf("roles reads %d, want 2", r.q.count("roles"))
	}
	var once sync.Once
	r.q.hook = func(label string, _ uuid.UUID) {
		if label == "cells" {
			once.Do(func() { r.l.Invalidate(wsA) })
		}
	}
	r.l.Invalidate(wsA)
	_, _ = r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if r.l.wsC.size() != 0 {
		t.Error("a load that began before Invalidate published its result")
	}
}
