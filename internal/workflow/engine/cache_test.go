package engine_test

import (
	"context"
	"sync"
	"testing"
)

// F06 8.2: the snapshot is cached per workflow epoch; a bumped epoch or an Invalidate reloads; workspaces never share entries.
func TestCacheEpochAndInvalidate(t *testing.T) {
	r := newRig(t, "free", edge("e1", ptr(stA), stB, false))
	run := func() {
		if _, err := r.svc.CheckChange(context.Background(), r.q, move(stA, stB, userDev)); err != nil {
			t.Fatal(err)
		}
	}
	run()
	run()
	if r.repo.loads.Load() != 1 || r.repo.binds.Load() != 1 {
		t.Fatalf("warm: loads %d binds %d", r.repo.loads.Load(), r.repo.binds.Load())
	}
	r.epochs.n.Add(1)
	run()
	if r.repo.loads.Load() != 2 {
		t.Fatalf("after epoch bump: loads %d", r.repo.loads.Load())
	}
	r.svc.Invalidate(ws)
	run()
	if r.repo.loads.Load() != 3 {
		t.Fatalf("after Invalidate: loads %d", r.repo.loads.Load())
	}
}

func TestCacheConcurrentUse(t *testing.T) {
	r := newRig(t, "free", edge("e1", ptr(stA), stB, false))
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%8 == 0 {
				r.svc.Invalidate(ws)
			}
			if _, err := r.svc.AllowedMoves(context.Background(), r.q, movesIn(stA)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
