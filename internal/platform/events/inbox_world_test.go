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
}

type wRow struct {
	group  string
	marked bool
}

func newWorld(t *testing.T) *world {
	return &world{t: t, ws: uuid.New(), now: t0, rows: map[int]*wRow{}, done: map[Position]bool{}}
}

// add creates the row of event n; marked rows are visible to a catch-up as relayed.
func (x *world) add(n int, group string, marked bool) { x.rows[n] = &wRow{group, marked} }
func (x *world) mark(n int)                           { x.rows[n].marked = true }
func (x *world) tick(d time.Duration)                 { x.now = x.now.Add(d) }

func (x *world) handle(p Position) { x.feeds++; x.done[p] = true }

// deliver is a delivery of event n by the transport; prev is the predecessor named by the relay (0: none).
func (x *world) deliver(n, prev int) {
	h := PosHint{Position: pos(n), Group: x.rows[n].group}
	if prev > 0 {
		h.Prev = &PrevHint{Position: pos(prev), EventID: uuid.New()}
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
	var ns []int
	for n, r := range x.rows {
		if (s.Group == "" || r.group == s.Group) && s.From.Less(pos(n)) && !s.To.Less(pos(n)) {
			ns = append(ns, n)
		}
	}
	sort.Ints(ns)
	var seen []catchRow
	for _, n := range ns {
		if x.rows[n].marked {
			x.handle(pos(n))
		}
		seen = append(seen, catchRow{pos(n), x.rows[n].marked})
	}
	x.lost += x.w.verify("q", x.ws, s.Group, seen)
}

func (x *world) stream(group string) *stream { return x.w.st[watchKey{"q", group, x.ws}] }
func (x *world) tip(group string) int64      { return x.stream(group).tip.SyncID }
