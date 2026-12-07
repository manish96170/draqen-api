package events

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/google/uuid"
)

func runModel(t *testing.T, seed int64, long bool) {
	old := abandonGrace
	abandonGrace = 5 * time.Millisecond
	t.Cleanup(func() { abandonGrace = old })
	w := newWorld(t)
	m := &model{seed: seed, t: t, w: w, r: rand.New(rand.NewSource(seed)), long: long, c: &chaos{r: rand.New(rand.NewSource(seed + 1)), on: true}}
	m.install()
	for i := 0; i < 25; i++ {
		m.round()
		m.check("round")
	}
	// settle: every row is relayed, no more faults, the back-off is over: one clean call must leave nothing unhandled
	m.c.mu.Lock()
	m.c.on = false
	m.c.mu.Unlock()
	for _, r := range m.stream() {
		if !r.relayed {
			w.mark(r.n)
		}
	}
	for i := 0; i < 1000 && w.d.limiter().inflight.Load() != 0; i++ { // the orphans of the last round (their handlers were released) give their slots back
		time.Sleep(time.Millisecond)
	}
	m.healed.Store(true)
	w.clk.Advance(2 * gapBackoffMax)
	// the traffic stopped: what is pending is served by CatchUpDue alone, and a stream that was due ends with every row handled
	wasDue := w.state().Due
	if n, err := w.d.CatchUpDue(context.Background(), 10); err != nil || n > 1 {
		t.Fatalf("seed %d: %d %v", seed, n, err)
	}
	if s := w.state(); wasDue && ((s.Due && len(s.Gaps) == 0) || s.Token != "") {
		t.Fatalf("seed %d: CatchUpDue left work pending: %+v", seed, s)
	}
	m.check("drained")
	if wasDue {
		m.allHandled()
	}
	if _, err := w.catchUp(context.Background()); err != nil { // a delivery after the quiet: one clean call
		t.Fatal(err)
	}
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

func (m *model) install() {
	w, t, seed := m.w, m.t, m.seed
	w.d.cfg.Limiter = NewCatchUpLimiter(1 + int(seed%3))
	w.d2 = &Dispatcher{cfg: w.d.cfg, store: w, deliver: w.handle}
	w.d.cfg.OnCatchUp = func(ctx context.Context, s CatchUpSignal) { _, _ = w.d.CatchUp(ctx, s) }
	w.d2.cfg.OnCatchUp = func(ctx context.Context, s CatchUpSignal) { _, _ = w.d2.CatchUp(ctx, s) }
	w.onPage = func(Position, int) error {
		if m.c.roll(0.04) {
			return context.DeadlineExceeded
		}
		return nil
	}
	w.onFeed = func(id uuid.UUID) error {
		w.mu.Lock()
		var row *wRow
		for _, r := range w.rows {
			if r.id == id {
				row = r
			}
		}
		bad := row == nil || row.other || !row.relayed
		failing := row != nil && row.bad && !m.healed.Load()
		w.mu.Unlock()
		if bad {
			t.Errorf("seed %d: fed a row that is not a relayed row of the stream", seed)
		}
		switch {
		case failing:
			return errBoom
		case m.c.roll(0.02):
			panic("handler")
		case m.c.roll(0.02):
			m.c.mu.Lock()
			f := m.c.cancel
			m.c.mu.Unlock()
			f()
			return context.Canceled
		case m.c.roll(0.015): // a handler that ignores its context: the call must return by its deadline anyway
			m.c.mu.Lock()
			rel, f := m.c.rel, m.c.cancel
			m.c.mu.Unlock()
			time.AfterFunc(10*time.Millisecond, f)
			<-rel
		case m.c.roll(0.04):
			return errBoom
		}
		return nil
	}
}

func (m *model) allHandled() {
	w := m.w
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range m.stream() {
		if w.effects[r.id] == 0 {
			m.t.Fatalf("seed %d: relayed row %d was never handled", m.seed, r.n)
		}
	}
}
