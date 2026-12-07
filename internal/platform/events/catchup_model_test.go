package events

import (
	"context"
	"math/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// chaos injects the failures of the model: a timed-out page read, a failing handler, a panic and a cancelled call. All of them leave a call half done.
type chaos struct {
	mu     sync.Mutex
	r      *rand.Rand
	on     bool
	cancel context.CancelFunc
	rel    chan struct{} // released at the end of a round: handlers that ignore their context wait on it
}

func (c *chaos) roll(p float64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.on && c.r.Float64() < p
}

// model drives random outbox rows (holes, sparse queues, rows relayed late), deliveries, concurrent callers with injected faults and clock movement
// against the real CatchUp, and compares the durable state with a plain oracle after every round.
type model struct {
	t      *testing.T
	seed   int64
	w      *world
	c      *chaos
	r      *rand.Rand
	next   int
	long   bool // the clock may pass the one hour expiry: a tip may then pass a row that never arrived
	tip    Position
	run    int         // failing rows still to come in the streak under way
	healed atomic.Bool // the persistently failing handlers work again
}

func (m *model) stream() (out []*wRow) {
	for _, r := range m.w.rows {
		if !r.other {
			out = append(out, r)
		}
	}
	return out
}

// lateCommit makes a row commit below the cursor of a pass that ended behind blockers, which the commit order says cannot happen in a workspace; the catch-up must still
// find it within fullEvery (and the check of the tip waives it, since it may pass it inside that bound).
func (m *model) lateCommit() {
	w := m.w
	st := w.state()
	if !st.Blocked || st.Fresh || m.r.Intn(3) != 0 { // (while a pass from the tip is under way a late commit is the pass's own race, not the kept cursor's)
		return
	}
	for _, r := range m.stream() {
		n := r.n - 1 - m.r.Intn(3)
		if w.rows[n] == nil && st.Tip.Less(pos(n)) && !st.Cursor.Less(pos(n)) {
			row := w.add(n, true)
			row.late = true
			return
		}
	}
}

func (m *model) round() {
	w := m.w
	for i := m.r.Intn(6); i >= 0; i-- {
		m.next += 4 * (1 + m.r.Intn(3)) // (spaced out so that late commits fit between rows)
		_ = 0                           // holes in the position counter; positions are allocated in commit order, so a row never appears below an older one
		row := w.add(m.next, m.r.Intn(3) > 0)
		row.other, row.bad = m.r.Intn(4) == 0, m.r.Intn(12) == 0
		if m.run > 0 { // a long failing streak: more consecutive failures than the five that end a pass
			row.bad, m.run = true, m.run-1
		} else if m.r.Intn(15) == 0 {
			m.run = 6
		}
	}
	m.lateCommit()
	for _, r := range m.stream() {
		if !r.relayed && m.r.Intn(4) == 0 {
			w.mark(r.n)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	rel := make(chan struct{})
	m.c.mu.Lock()
	m.c.cancel, m.c.rel = cancel, rel
	m.c.mu.Unlock()
	var wg sync.WaitGroup
	for i := 1 + m.r.Intn(4); i > 0; i-- {
		var h *PosHint
		if rs := m.stream(); len(rs) > 0 && m.r.Intn(2) == 0 {
			if r := rs[m.r.Intn(len(rs))]; r.relayed {
				h = &PosHint{Position: pos(r.n), Prev: &PrevHint{Position: pos(r.n - 1 - m.r.Intn(2))}}
			}
		}
		kind, dd := m.r.Intn(4), w.d
		if m.r.Intn(2) == 0 {
			dd = w.d2
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = recover() }()
			switch {
			case h != nil:
				dd.hint(ctx, "q", w.ws, h)
			case kind == 0:
				_, _ = dd.CatchUpDue(ctx, 10)
			default:
				_, _ = dd.CatchUp(ctx, CatchUpSignal{Queue: "q", Workspace: w.ws})
			}
		}()
	}
	wg.Wait()
	cancel()
	close(rel)
	step := time.Duration(m.r.Intn(90)) * time.Second
	if m.long {
		step *= 20
	}
	w.clk.Advance(step)
}

func (m *model) check(where string) {
	w := m.w
	s := w.state()
	if s.Token != "" {
		m.t.Fatalf("seed %d, %s: lease leaked: %+v", m.seed, where, s)
	}
	if s.Tip.Less(m.tip) {
		m.t.Fatalf("seed %d, %s: tip went back from %+v to %+v", m.seed, where, m.tip, s.Tip)
	}
	m.tip = s.Tip
	if !m.long && w.clk.Now().Sub(t0) <= gapMaxAge && w.m.get("consumer_catchup_unresolved_total") > 0 { // nothing is given up before an hour has passed
		m.t.Fatalf("seed %d, %s: a gap was given up within the hour", m.seed, where)
	}
	if w.m.get("consumer_catchup_unresolved_total") > 0 {
		return // a gap was given up after an hour (the settle phase of any seed may pass it): the tip may pass a row that never arrived
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, r := range m.stream() {
		if !s.Tip.Less(pos(r.n)) && w.effects[r.id] == 0 && !r.late {
			m.t.Fatalf("seed %d, %s: tip %+v passed the unhandled row %d (relayed %v), state %+v", m.seed, where, s.Tip, r.n, r.relayed, s)
		}
	}
}
