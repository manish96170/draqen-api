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
	if r.Intn(2) == 0 {
		groups = []string{"a", "b", "c"}
	}
	last := map[string]int{}
	var steps []step
	markAt := time.Duration(0)
	for e := 1; e <= n; e++ {
		g := groups[r.Intn(len(groups))]
		x.add(e, g, false)
		markAt += time.Duration(r.Intn(40)) * time.Second
		steps = append(steps, step{at: markAt, mark: e})
		prev := last[g]
		if r.Intn(5) == 0 {
			prev = 0 // first event of a relay batch of a grouped queue names no predecessor
		}
		last[g] = e
		for i := []int{0, 1, 1, 1, 2, 3}[r.Intn(6)]; i > 0; i-- {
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
	steps := plan(rand.New(rand.NewSource(seed)), x)
	first, high := map[string]int{}, map[string]int{}
	for _, s := range steps {
		x.now = t0.Add(s.at)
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
				if row.group == sig.Group && first[g] < m && !sig.From.Less(pos(m)) && !x.done[pos(m)] && row.marked {
					t.Fatalf("seed %d: catch-up from %v skips the unhandled marked row %d", seed, sig.From, m)
				}
			}
		}
	}
	for e := range x.rows {
		x.rows[e].marked = true
	}
	for round := 0; round < 40; round++ {
		x.tick(61 * time.Second)
		for _, h := range high {
			x.deliver(h, 0)
			memoryBounded(t, seed, x)
		}
	}
	for e, row := range x.rows {
		if g := row.group; high[g] != 0 && e > first[g] && e <= high[g] && !x.done[pos(e)] {
			t.Fatalf("seed %d: marked event %d of group %q never handled (first %d high %d)", seed, e, g, first[g], high[g])
		}
	}
	if x.lost != 0 {
		t.Fatalf("seed %d: %d gaps given up", seed, x.lost)
	}
}
