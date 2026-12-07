package events

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

var t0 = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func pos(n int) Position { return Position{SyncID: int64(n), Micros: int64(n)} }

type wRow struct {
	n         int
	id        uuid.UUID
	other     bool // routed to another queue: SQL never returns it
	relayed   bool
	late      bool // committed below the cursor of a pass under way (the documented exposure of the commit-order assumption, bounded by fullEvery)
	bad       bool // its handler fails persistently until healed
	relayedAt time.Time
	created   time.Time
}

type cmetrics struct {
	mu sync.Mutex
	n  map[string]float64
}

func (m *cmetrics) Count(_ context.Context, name string, v float64, _ ...obs.Dim) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n[name] += v
}
func (m *cmetrics) Timing(context.Context, string, time.Duration, ...obs.Dim) {}
func (m *cmetrics) get(name string) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n[name]
}

// world is Postgres and the handler in memory: the outbox rows of one workspace, the state rows of the catch-up (the same pure lease rules as the real
// store, one mutex as the row lock), and an inbox (a row has its effect once however often it is fed). It is a catchStore, so the real CatchUp and hint run.
type world struct {
	t          *testing.T
	mu         sync.Mutex
	clk        *clock.FakeClock
	ws         uuid.UUID
	rows       map[int]*wRow
	states     map[catchKey]*catchState
	effects    map[uuid.UUID]int
	feeds      int
	froms      []Position // the `from` of every page read
	holders    int
	maxHold    int
	d, d2      *Dispatcher // two dispatchers of one pool: they share a limiter
	recheckErr error
	m          *cmetrics
	onPage     func(from Position, call int) error // runs outside the lock; may block, fail or sleep
	onRead     func(call int)                      // runs after a page was read (outside the lock): rows may change under the reader
	onFeed     func(id uuid.UUID) error
	onFeedC    func(ctx context.Context, id uuid.UUID) error // the same with the handler context (slow handlers that honour it)
	sigs       []CatchUpSignal
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, clk: clock.Fake(t0), ws: uuid.New(), rows: map[int]*wRow{}, states: map[catchKey]*catchState{}, effects: map[uuid.UUID]int{}, m: &cmetrics{n: map[string]float64{}}}
	w.d = &Dispatcher{cfg: DispatcherConfig{Clock: w.clk, Metrics: w.m, OnCatchUp: func(ctx context.Context, s CatchUpSignal) {
		w.mu.Lock()
		w.sigs = append(w.sigs, s)
		w.mu.Unlock()
	}}, store: w, deliver: w.handle}
	return w
}

func (w *world) key() catchKey { return catchKey{queue: "q", ws: w.ws} }

// add creates the outbox row of event n; relayed rows are visible to a catch-up as relayed.
func (w *world) add(n int, relayed bool) *wRow {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := &wRow{n: n, id: uuid.New(), relayed: relayed, relayedAt: w.clk.Now(), created: w.clk.Now()}
	w.rows[n] = r
	return r
}
func (w *world) addMany(from, to int, relayed bool) {
	for n := from; n <= to; n++ {
		w.add(n, relayed)
	}
}
func (w *world) mark(n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rows[n].relayed, w.rows[n].relayedAt = true, w.clk.Now()
}
func (w *world) state() catchState {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s := w.states[w.key()]; s != nil {
		return *s
	}
	return catchState{}
}
func (w *world) effect(n int) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.effects[w.rows[n].id]
}
func (w *world) catchUp(ctx context.Context) (int, error) {
	return w.d.CatchUp(ctx, CatchUpSignal{Queue: "q", Workspace: w.ws})
}

// handle is Deliver: the inbox gives the event its effect once.
func (w *world) handle(ctx context.Context, _ string, _ uuid.UUID, _ string, payload []byte) error {
	var r ref
	if err := json.Unmarshal(payload, &r); err != nil {
		return err
	}
	if w.onFeedC != nil {
		if err := w.onFeedC(ctx, r.OutboxID); err != nil {
			return err
		}
	}
	if w.onFeed != nil {
		if err := w.onFeed(r.OutboxID); err != nil {
			return err
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.feeds++
	w.effects[r.OutboxID] = 1
	return nil
}

// ageOut runs minute-spaced passes until the stream has given up its blockers: an hour after the first blocked pass, at the end of a pass that read from the tip.
func (w *world) ageOut() {
	for i := 0; i < 400; i++ {
		_, _ = w.catchUp(context.Background())
		if w.clk.Now().Sub(t0) > gapMaxAge && w.gaps() > 0 {
			return
		}
		w.clk.Advance(time.Minute)
	}
}
