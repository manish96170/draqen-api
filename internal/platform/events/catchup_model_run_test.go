package events

import (
	"math/rand"
	"testing"
	"time"
)

func runModel(t *testing.T, seed int64, long bool) {
	old := abandonGrace
	abandonGrace = 5 * time.Millisecond
	t.Cleanup(func() { abandonGrace = old })
	oldLimit, oldGaps := catchupLimit, maxGapRows
	catchupLimit, maxGapRows = 3+int(seed%5), 2+int(seed%4) // small pages and a small pend list: overflow and multi-page passes are the common case
	t.Cleanup(func() { catchupLimit, maxGapRows = oldLimit, oldGaps })
	w := newWorld(t)
	m := &model{seed: seed, t: t, w: w, r: rand.New(rand.NewSource(seed)), long: long, c: &chaos{r: rand.New(rand.NewSource(seed + 1)), on: true}}
	m.install()
	for i := 0; i < 25; i++ {
		m.round()
		m.check("round")
	}
	m.settle()
	m.check("settled")
	m.allHandled()
	if lim := w.d.limiter(); lim.peak.Load() > lim.limit {
		t.Fatalf("seed %d: %d passes at once on one pool, limit %d", seed, lim.peak.Load(), lim.limit)
	}
	if w.maxHold > 1 && !long {
		t.Fatalf("seed %d: %d readers overlapped", seed, w.maxHold)
	}
}

func TestCatchUpModelAgainstTheOracle(t *testing.T) {
	seeds := 150
	if testing.Short() {
		seeds = 30
	}
	for seed := int64(0); seed < int64(seeds); seed++ {
		runModel(t, seed, false)
	}
}

func TestCatchUpModelWithGapsThatExpire(t *testing.T) {
	for seed := int64(1000); seed < 1040; seed++ {
		runModel(t, seed, true)
	}
}
