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

// requireRefusedHandled: once every call has ended and no budget cuts a pass short, the rows a refused call asked for are handled without any new delivery.
func requireRefusedHandled(t *testing.T, seed int64, x *world) {
	t.Helper()
	if x.budget == 0 {
		for _, ps := range x.refused {
			for _, p := range ps {
				if !x.done[p] {
					t.Fatalf("seed %d: row %v of a refused catch-up range was never handled", seed, p)
				}
			}
		}
	}
	x.refused = nil
}

func requireHandled(t *testing.T, seed int64, x *world, first, high map[string]int, except int) {
	t.Helper()
	for e, row := range x.rows {
		if g := row.group; !row.other && e != except && high[g] != 0 && e > first[g] && e <= high[g] && !x.done[x.p(e)] {
			t.Fatalf("seed %d: marked event %d of group %q never handled (first %d high %d)", seed, e, g, first[g], high[g])
		}
	}
}
