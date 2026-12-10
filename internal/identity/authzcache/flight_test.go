package authzcache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestConcurrentColdLoadsRunOnce(t *testing.T) {
	r := newRig(t, nil)
	r.q.hook = func(label string, _ uuid.UUID) {
		if label == "roles" {
			time.Sleep(30 * time.Millisecond)
		}
	}
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
			if err != nil || len(s.Roles) != 2 {
				t.Errorf("load: %v", err)
			}
		}()
	}
	wg.Wait()
	if n := r.q.count("roles"); n != 1 {
		t.Errorf("32 concurrent callers built %d times, want 1", n)
	}
}

func TestConcurrentActorLoadsRunOnce(t *testing.T) {
	r := newRig(t, nil)
	r.q.hook = func(label string, _ uuid.UUID) {
		if label == "member" {
			time.Sleep(30 * time.Millisecond)
		}
	}
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.l.Actor(r.ctx(wsA), r.q, wsA, u1); err != nil {
				t.Errorf("load: %v", err)
			}
		}()
	}
	wg.Wait()
	if n := r.q.count("member"); n != 1 {
		t.Errorf("built %d times, want 1", n)
	}
}

func TestErrorsAreNeverCached(t *testing.T) {
	r := newRig(t, nil)
	r.q.fail["cells"] = errFake
	if _, err := r.l.Workspace(r.ctx(wsA), r.q, wsA); !errors.Is(err, errFake) {
		t.Fatalf("got %v", err)
	}
	delete(r.q.fail, "cells")
	s, err := r.l.Workspace(r.ctx(wsA), r.q, wsA)
	if err != nil || len(s.Roles) != 2 {
		t.Fatalf("after the failure: %v", err)
	}
	if r.rec.get(KindWorkspace, OpLoadError) != 1 {
		t.Errorf("events: %v", r.rec.n)
	}
}

func TestFollowerSurvivesALeaderThatWasCancelled(t *testing.T) {
	var f flight[int, int]
	started, release := make(chan struct{}), make(chan struct{})
	lctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _, err := f.do(lctx, 1, func() (int, error) {
			close(started)
			<-release
			return 0, lctx.Err()
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("leader: %v", err)
		}
	}()
	<-started
	var ran atomic.Int32
	got := make(chan int, 1)
	go func() {
		v, _, err := f.do(context.Background(), 1, func() (int, error) { ran.Add(1); return 7, nil })
		if err != nil {
			t.Errorf("follower: %v", err)
		}
		got <- v
	}()
	for f.waiting.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	close(release)
	wg.Wait()
	if v := <-got; v != 7 || ran.Load() != 1 {
		t.Errorf("follower got %d after %d own runs, want 7 after 1", v, ran.Load())
	}
}

func TestFollowerStopsWithItsOwnContext(t *testing.T) {
	var f flight[int, int]
	started, release := make(chan struct{}), make(chan struct{})
	go func() {
		_, _, _ = f.do(context.Background(), 1, func() (int, error) { close(started); <-release; return 1, nil })
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := f.do(ctx, 1, func() (int, error) { return 2, nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
	close(release)
}

func TestPanickingLoadReleasesTheKey(t *testing.T) {
	var f flight[int, int]
	func() {
		defer func() { _ = recover() }()
		_, _, _ = f.do(context.Background(), 1, func() (int, error) { panic("boom") })
	}()
	v, _, err := f.do(context.Background(), 1, func() (int, error) { return 3, nil })
	if v != 3 || err != nil {
		t.Errorf("after a panic: %d %v", v, err)
	}
}
