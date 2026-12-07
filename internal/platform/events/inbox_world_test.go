package events

import (
	"sort"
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
	failer  func() bool  // decides whether a catch-up call fails (nil: never)
	refused [][]Position // per refused call: the marked rows of its range
	maxN    int          // highest event number the model planned (rows may be missing: holes)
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
	return &world{t: t, ws: uuid.New(), now: t0, rows: map[int]*wRow{}, done: map[Position]bool{}}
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

func (x *world) catchUp(s CatchUpSignal) {
	from, to, p, ok := x.w.begin("q", x.ws, s.Group, s.From, s.To)
	if !ok { // refused: remember which rows were marked in the range, a follow-up must have handled them once every call has ended
		x.refused = append(x.refused, x.markedIn(s))
		return
	}
	orig := s
	s.To = to
	if x.failer != nil && x.failer() { // a read error or a cancellation: the transport retries the original signal later
		x.retries = append(x.retries, orig)
		x.endCall(s, p, nil, from, false, true)
		return
	}
	if x.fail {
		x.endCall(s, p, nil, from, false, true)
		return
	}
	var ns []int
	for n, r := range x.rows {
		if !r.other && (s.Group == "" || r.group == s.Group) && from.Less(x.p(n)) && !s.To.Less(x.p(n)) {
			ns = append(ns, n)
		}
	}
	sort.Ints(ns)
	upTo, complete := s.To, true
	if x.budget > 0 && len(ns) > x.budget {
		ns, complete = ns[:x.budget], false
		upTo = pos(ns[len(ns)-1])
	}
	var seen []catchRow
	for _, n := range ns {
		if x.rows[n].marked {
			x.handle(x.p(n))
		}
		seen = append(seen, catchRow{x.p(n), x.rows[n].marked})
	}
	x.scanned += len(ns)
	finish := func() { x.endCall(s, p, seen, upTo, complete, false) }
	if x.hold != nil && x.hold() { // the call is still under way: the world moves on and it ends later
		x.pending = append(x.pending, finish)
		return
	}
	finish()
}

// markedIn lists the marked rows of the stream in the signal's range as of now.
func (x *world) markedIn(s CatchUpSignal) (ps []Position) {
	for n, r := range x.rows {
		if !r.other && r.marked && (s.Group == "" || r.group == s.Group) && s.From.Less(x.p(n)) && !s.To.Less(x.p(n)) {
			ps = append(ps, x.p(n))
		}
	}
	return ps
}

// endCall tells the watch how the call ended and runs the follow-up it asks for.
func (x *world) endCall(s CatchUpSignal, p *pass, seen []catchRow, upTo Position, complete, failed bool) {
	lost, more := x.w.verify("q", x.ws, s.Group, p, seen, upTo, complete, failed)
	x.lost += lost
	if more {
		x.catchUp(s)
	}
}

// flush ends the held catch-up calls, in the order they were started.
func (x *world) flush() {
	for len(x.pending) > 0 || len(x.retries) > 0 {
		if len(x.pending) > 0 {
			f := x.pending[0]
			x.pending = x.pending[1:]
			f()
			continue
		}
		sig, failer := x.retries[0], x.failer
		x.retries, x.failer = x.retries[1:], nil // a retry succeeds
		x.catchUp(sig)
		x.failer = failer
	}
}

func (x *world) stream(group string) *stream { return x.w.st[watchKey{"q", group, x.ws}] }
func (x *world) tip(group string) int64      { return x.stream(group).tip.SyncID }
