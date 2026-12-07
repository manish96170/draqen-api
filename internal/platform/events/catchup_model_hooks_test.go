package events

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

func (m *model) settle() {
	w, t, seed := m.w, m.t, m.seed
	// settle: every row is relayed, no more faults, the back-off is over: one clean call must leave nothing unhandled
	m.c.mu.Lock()
	m.c.on = false
	m.c.mu.Unlock()
	for _, r := range m.stream() {
		if !r.relayed {
			w.mark(r.n)
		}
	}
	for i := 0; i < 30000 && w.d.limiter().inflight.Load() != 0; i++ { // the orphans of the last round (their handlers were released) give their slots back (a slow runner takes a while)
		time.Sleep(time.Millisecond)
	}
	m.passesWhileDown()
	m.healthyHandled()
	m.healed.Store(true)
	w.clk.Advance(2 * gapBackoffMax)
	// the traffic stopped: what is pending is served by CatchUpDue alone (a call may read a single small page, so it takes several: a pass that does not move
	// forward fails here), and a stream that was due ends with every row handled
	wasDue := w.state().Due
	m.drain()
	if s := w.state(); wasDue && ((s.Due && len(s.Gaps) == 0) || s.Token != "") {
		t.Fatalf("seed %d: CatchUpDue left work pending: %+v", seed, s)
	}
	m.check("drained")
	if wasDue {
		m.allHandled()
	}
	last := Position{}
	for _, r := range m.stream() {
		if last.Less(pos(r.n)) {
			last = pos(r.n)
		}
	}
	for i := 0; w.state().Tip != last; i++ { // a delivery after the quiet: calls until the stream is read to its end
		if i > 1000 {
			t.Fatalf("seed %d: the stream is not read to its end: %+v", seed, w.state())
		}
		if _, err := w.catchUp(context.Background()); err != nil && !errors.Is(err, ErrCatchUpBusy) {
			t.Fatal(err)
		}
		w.clk.Advance(2 * gapBackoffMax)
	}
}

func (m *model) install() {
	w, t, seed := m.w, m.t, m.seed
	w.d.cfg.Limiter = NewCatchUpLimiter(1 + int(seed%3))
	if seed%2 == 1 {
		w.d.cfg.PassBudget = time.Nanosecond // one page per call
	}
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

// allHandled: every relayed row is handled, except the ones an expiry could not record (more than maxGapRows unrelayed positions at once): each of those was counted
// as overflow, so the rows left unhandled never outnumber the counter.
func (m *model) allHandled() {
	w := m.w
	w.mu.Lock()
	defer w.mu.Unlock()
	lost, which := 0, ""
	for _, r := range m.stream() {
		if w.effects[r.id] == 0 {
			lost++
			which += fmt.Sprintf(" %d(late=%v bad=%v relayed=%v)", r.n, r.late, r.bad, r.relayed)
		}
	}
	if over := int(w.m.get("consumer_catchup_abandoned_overflow_total")); lost > over {
		m.t.Fatalf("seed %d: %d relayed rows were never handled, %d counted as overflow:%s; state %+v", m.seed, lost, over, which, w.states[w.key()])
	}
}

// passesWhileDown runs passes with the failing handlers still down: the healthy rows are handled all the same (the clock moves only as far as a back-off needs).
func (m *model) passesWhileDown() {
	w := m.w
	for i := 0; i < 70; i++ { // the failing handlers are still down: the healthy rows are handled all the same (the clock moves only as far as a back-off needs)
		_, _ = w.d.CatchUpDue(context.Background(), 10)
		_, _ = w.catchUp(context.Background())
		if na := time.UnixMicro(w.state().NextAt); na.After(w.clk.Now()) {
			w.clk.Set(na)
		}
	}
}

// drain serves what is pending with CatchUpDue alone until nothing is due (a call may read a single small page, so it takes several: a pass that does not move
// forward fails here); a slot still held by an orphan only makes it wait.
func (m *model) drain() {
	w, t, seed := m.w, m.t, m.seed
	for i := 0; ; i++ {
		if i > 6000 {
			t.Fatalf("seed %d: CatchUpDue does not converge: %+v", seed, w.state())
		}
		n, err := w.d.CatchUpDue(context.Background(), 10)
		if errors.Is(err, ErrCatchUpBusy) { // an orphan still holds a slot: wait for it
			time.Sleep(5 * time.Millisecond)
			continue
		}
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		if n == 0 {
			break
		}
		w.clk.Advance(2 * gapBackoffMax)
	}
}
