package events

import (
	"math/rand"
	"sort"
	"testing"
	"time"
)

// A deterministic randomized model of the watch against an oracle (no database, simulated clock, 500 seeds). Per seed: events with random groups, rows
// that become marked in position order at random times, a transport that loses, duplicates and reorders deliveries (before or after the mark), relay
// hints that sometimes carry no prev (first event of a batch), and a catch-up that sees exactly the rows marked at that moment.
//
// Invariants: (1) the lower bound of every catch-up never exceeds the smallest unhandled row of its stream (every row above the first position seen and
// at or below From is handled); (2) liveness: once the rows are marked and the stream keeps delivering, every marked row up to the highest delivered
// position of its stream is handled; (3) memory: handled positions are above the tip and bounded; (4) no gap is given up within the simulated time.
func TestWatchModelSeeds(t *testing.T) {
	for seed := int64(0); seed < 500; seed++ {
		runModel(t, seed)
	}
}

type step struct {
	at   time.Duration
	mark int // event to mark, or 0
	del  int // event delivered, or 0
	prev int
}

// plan builds the events (rows in x), the marks and the deliveries of a seed, sorted by time.
func plan(r *rand.Rand, x *world) []step {
	n, groups := 4+r.Intn(30), []string{""}
	x.maxN = n
	if r.Intn(2) == 0 {
		groups = []string{"a", "b", "c"}
	}
	last := map[string]int{}
	var steps []step
	markAt := time.Duration(0)
	for e := 1; e <= n; e++ {
		if r.Intn(6) == 0 {
			continue // a hole: the counter skipped it (a rolled-back transaction), there is no row
		}
		if r.Intn(3) == 0 {
			x.addOther(e) // a row of another queue: a sparse stream
			continue
		}
		g := groups[r.Intn(len(groups))]
		x.add(e, g, false)
		x.rows[e].old = r.Intn(5) == 0
		markAt += time.Duration(r.Intn(40)) * time.Second
		steps = append(steps, step{at: markAt, mark: e})
		prev := last[g]
		if r.Intn(5) == 0 {
			prev = 0 // first event of a relay batch of a grouped queue names no predecessor
		}
		last[g] = e
		for i := []int{0, 0, 0, 1, 2, 3}[r.Intn(6)]; i > 0; i-- {
			steps = append(steps, step{at: time.Duration(r.Intn(900)) * time.Second, del: e, prev: prev})
		}
	}
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].at < steps[j].at })
	return steps
}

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

func runModel(t *testing.T, seed int64) {
	t.Helper()
	x := newWorld(t)
	rnd := rand.New(rand.NewSource(seed))
	if rnd.Intn(3) == 0 {
		defer func(old int) { blockerCap = old }(blockerCap)
		blockerCap = 1 + rnd.Intn(3) // blocker runs longer than what is remembered
	}
	x.budget = rnd.Intn(4) // 0: unlimited, else a few rows per call: passes span several calls
	if rnd.Intn(2) == 0 {  // calls that stay open while the world moves on: overlapping passes
		x.hold = func() bool { return rnd.Intn(2) == 0 }
	}
	steps := plan(rnd, x)
	first, high := map[string]int{}, map[string]int{}
	for _, s := range steps {
		x.now = t0.Add(s.at)
		if rnd.Intn(3) == 0 {
			x.flush()
		}
		if s.mark != 0 {
			x.mark(s.mark)
			continue
		}
		g := x.rows[s.del].group
		if first[g] == 0 {
			first[g] = s.del
		}
		high[g] = max(high[g], s.del)
		before := len(x.sigs)
		x.deliver(s.del, s.prev)
		memoryBounded(t, seed, x)
		for _, sig := range x.sigs[before:] {
			for m, row := range x.rows {
				if row.group == sig.Group && first[g] < m && !sig.From.Less(pos(m)) && !x.done[x.p(m)] && row.marked {
					t.Fatalf("seed %d: catch-up from %v skips the unhandled marked row %d", seed, sig.From, m)
				}
			}
		}
	}
	x.flush()
	settle(t, seed, x, first, high)
}

// settle marks everything except the lowest unhandled row above the first position seen of its stream, which stays in flight for 40 rounds. It blocks
// the tip, so the rest must still be recovered by the scan cursor (a restart at the tip would re-read the blocker for ever with a small budget).
func settle(t *testing.T, seed int64, x *world, first, high map[string]int) {
	t.Helper()
	held := 0
	for e := 1; e <= x.maxN && held == 0; e++ {
		if row := x.rows[e]; row != nil && !row.other && first[row.group] != 0 && e > first[row.group] && e <= high[row.group] && !x.done[x.p(e)] {
			held = e
		}
	}
	for e, row := range x.rows {
		row.marked = !row.other && e != held
	}
	for round := 0; round < 80; round++ {
		if round == 40 {
			requireHandled(t, seed, x, first, high, held)
			if held != 0 {
				x.mark(held)
			}
		}
		x.tick(31 * time.Second)
		for _, h := range high {
			x.deliver(h, 0)
			memoryBounded(t, seed, x)
		}
		if round%2 == 1 {
			x.flush()
		}
	}
	requireHandled(t, seed, x, first, high, 0)
	if x.lost != 0 {
		t.Fatalf("seed %d: %d gaps given up", seed, x.lost)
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
