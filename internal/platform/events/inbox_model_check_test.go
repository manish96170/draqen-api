package events

import "testing"

func memoryBounded(t *testing.T, seed int64, x *world) {
	t.Helper()
	if len(x.w.st) > watchCap {
		t.Fatalf("seed %d: %d streams", seed, len(x.w.st))
	}
	for g, s := range x.w.st {
		if len(s.handled) > handledCap {
			t.Fatalf("seed %d: memory %d", seed, len(s.handled))
		}
		for p := range s.handled {
			if !s.tip.Less(p) {
				t.Fatalf("seed %d %v: handled %v not above the tip %v", seed, g, p, s.tip)
			}
		}
	}
}

// requireIdle: once every call has ended nobody waits and every stream is free.
func requireIdle(t *testing.T, seed int64, x *world) {
	t.Helper()
	if len(x.waiters) != 0 || len(x.pending) != 0 {
		t.Fatalf("seed %d: %d waiters, %d open calls after the flush", seed, len(x.waiters), len(x.pending))
	}
	for k, s := range x.w.st {
		if s.users != 0 || len(s.sem) != 0 {
			t.Fatalf("seed %d: stream %v still used (%d users, guard %d)", seed, k, s.users, len(s.sem))
		}
	}
}

func requireHandled(t *testing.T, seed int64, x *world, first, high map[string]int, except int) {
	t.Helper()
	for e, row := range x.rows {
		if g := row.group; !row.other && e != except && high[g] != 0 && e > first[g] && e <= high[g] && !x.done[x.p(e)] {
			t.Fatalf("seed %d: marked event %d of group %q never handled (first %d high %d)", seed, e, g, first[g], high[g])
		}
	}
}

// tryEvict asks the watch to forget a stream while every stream is used by a call: none may go.
func (x *world) tryEvict(t *testing.T, seed int64) {
	t.Helper()
	for _, s := range x.w.st {
		if s.users == 0 {
			return
		}
	}
	n := len(x.w.st)
	x.w.mu.Lock()
	x.w.evictOne()
	x.w.mu.Unlock()
	if len(x.w.st) != n {
		t.Fatalf("seed %d: a stream in use was evicted", seed)
	}
}

// requireClean: after the settle every range that was marked for a rescan (a delivery behind the cursor, a call that gave up) has been read.
func requireClean(t *testing.T, seed int64, x *world) {
	t.Helper()
	for k, s := range x.w.st {
		if s.dirty {
			t.Fatalf("seed %d: stream %v still waits to rescan from %v", seed, k, s.dirtyMin)
		}
	}
}
