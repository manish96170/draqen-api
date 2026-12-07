package events

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

var t0 = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func pos(n int) Position { return Position{SyncID: int64(n), Micros: int64(n)} }

// world is the stand-in for Postgres and the dispatcher around one watch (no database): the outbox rows of a workspace with their marked flag, the
// handler (an inbox: a position is handled once), and the same catch-up the Dispatcher does (read the rows of the range, feed the marked ones, tell the
// watch). The wiring that OnCatchUp performs in production is done here by deliver.
type world struct {
	t       *testing.T
	w       watch
	ws      uuid.UUID
	now     time.Time
	rows    map[int]*wRow
	done    map[Position]bool
	feeds   int // handler or inbox calls, duplicates included
	sigs    []CatchUpSignal
	sigTime []time.Time
	lost    int
	budget  int         // stream rows one catch-up call reads (0: unlimited)
	scanned int         // rows read by all catch-up calls
	fail    bool        // the next catch-up reads fail before any progress
	hold    func() bool // decides whether a catch-up call stays open (nil: never)
	pending []func()
	retries []CatchUpSignal
	failer  func() bool // decides whether a catch-up call fails (nil: never)
	waiters []waiter
	busy    map[*stream]bool
	cancel  func() bool // decides whether a waiting call is cancelled (nil: never)
	maxN    int         // highest event number the model planned (rows may be missing: holes)
}

type wRow struct {
	group  string
	marked bool
	other  bool // routed to another queue: the stream never sees it
	old    bool // created_at far from its neighbours (a time-keyed event, a long transaction, a skewed clock): only the micros of its position differ
}

// p is the position of event n: ordered by sync id first, so an old creation time never changes the order.
func (x *world) p(n int) Position {
	if r := x.rows[n]; r != nil && r.old {
		return Position{SyncID: int64(n), Micros: int64(n) - 72*3600*1_000_000}
	}
	return pos(n)
}

func newWorld(t *testing.T) *world {
	return &world{t: t, ws: uuid.New(), now: t0, rows: map[int]*wRow{}, done: map[Position]bool{}, busy: map[*stream]bool{}}
}

// add creates the row of event n; marked rows are visible to a catch-up as relayed.
func (x *world) add(n int, group string, marked bool) {
	x.rows[n] = &wRow{group: group, marked: marked}
}
func (x *world) addOther(n int)       { x.rows[n] = &wRow{other: true} }
func (x *world) mark(n int)           { x.rows[n].marked = true }
func (x *world) tick(d time.Duration) { x.now = x.now.Add(d) }

func (x *world) handle(p Position) { x.feeds++; x.done[p] = true }

// deliver is a delivery of event n by the transport; prev is the predecessor named by the relay (0: none).
func (x *world) deliver(n, prev int) {
	h := PosHint{Position: x.p(n), Group: x.rows[n].group}
	if prev > 0 {
		h.Prev = &PrevHint{Position: x.p(prev), EventID: uuid.New()}
	}
	x.handle(h.Position)
	sig, ok, lost := x.w.observe(x.now, "q", x.ws, h)
	if lost {
		x.lost++
	}
	if ok {
		x.sigs, x.sigTime = append(x.sigs, sig), append(x.sigTime, x.now)
		x.catchUp(sig)
	}
}

// flush ends the held calls in the order they were started, lets the waiters run and retries the failed ones (a retry succeeds).
func (x *world) flush() {
	for len(x.pending) > 0 || len(x.retries) > 0 {
		if len(x.pending) > 0 {
			f := x.pending[0]
			x.pending = x.pending[1:]
			f()
			continue
		}
		sig, failer, cancel := x.retries[0], x.failer, x.cancel
		x.retries, x.failer, x.cancel = x.retries[1:], nil, nil
		x.catchUp(sig)
		x.failer, x.cancel = failer, cancel
	}
}

func (x *world) stream(group string) *stream { return x.w.st[watchKey{"q", group, x.ws}] }
func (x *world) tip(group string) int64      { return x.stream(group).tip.SyncID }
