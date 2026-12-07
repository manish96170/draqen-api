package events

import (
	"context"
	"sort"
)

// waiter is a call that found the stream busy and waits for the guard.
type waiter struct {
	st *stream
	s  CatchUpSignal
}

// catchUp is the call of a signal: it takes the guard of its stream or waits for it.
func (x *world) catchUp(s CatchUpSignal) {
	st := x.w.join("q", x.ws, s.Group)
	select {
	case st.sem <- struct{}{}:
		x.run(st, s)
	default:
		x.waiters = append(x.waiters, waiter{st, s})
	}
}

// run is a call that owns the guard: it reads the stream's rows of its range as of now and ends at once, or later when the call is held open.
func (x *world) run(st *stream, s CatchUpSignal) {
	if x.busy[st] {
		x.t.Fatal("two calls own one stream")
	}
	x.busy[st] = true
	from, p := x.w.begin(st, s.From)
	if x.failer != nil && x.failer() || x.fail { // a read error, a cancellation or a panic: the transport retries the signal later
		if !x.fail {
			x.retries = append(x.retries, s)
		}
		x.endCall(st, p, nil, from, false, true)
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
	finish := func() { x.endCall(st, p, seen, upTo, complete, false) }
	if x.hold != nil && x.hold() { // the call is still under way, and keeps the guard: the world moves on and it ends later
		x.pending = append(x.pending, finish)
		return
	}
	finish()
}

// endCall tells the watch how the call ended, gives the guard back and wakes the next waiter of the stream (or cancels it).
func (x *world) endCall(st *stream, p *pass, seen []catchRow, upTo Position, complete, failed bool) {
	x.lost += x.w.verify(st, p, seen, upTo, complete, failed)
	x.busy[st] = false
	x.w.leave(st)
	for {
		i := 0
		for i < len(x.waiters) && x.waiters[i].st != st {
			i++
		}
		if i == len(x.waiters) {
			return
		}
		w := x.waiters[i]
		x.waiters = append(x.waiters[:i:i], x.waiters[i+1:]...)
		if x.cancel != nil && x.cancel() { // the wait ended on its context: the call fails and the transport retries it
			x.w.drop(st)
			x.retries = append(x.retries, w.s)
			continue
		}
		_ = x.w.enter(context.Background(), st)
		x.run(st, w.s)
		return
	}
}
