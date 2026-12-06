package events

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	watchCap     = 10000 // streams kept
	aheadCap     = 1000  // events handled behind an open gap, per stream
	gapRetries   = 6     // catch-up signals per gap (the first one included)
	gapBackoff   = 2 * time.Second
	gapBackoffTo = time.Minute
)

// watch keeps, per (queue, workspace, group), a chain tip in this process: the position of the newest event whose predecessor chain was seen. It is
// a hint store: bounded, in memory, lost on a restart (the first sight of a stream raises nothing), never consulted to accept or refuse a delivery.
// An event whose predecessor was not seen is kept in ahead and the tip does NOT move past it, so the gap stays open until the missing event arrives
// (from the transport or from a catch-up, see learn) and is signalled again on later deliveries, with back-off, up to gapRetries times.
type watch struct {
	mu sync.Mutex
	st map[watchKey]*stream
}

type watchKey struct {
	queue, group string
	ws           uuid.UUID
}

type aheadEv struct {
	pos  Position
	prev uuid.UUID
}

type stream struct {
	tip      Position
	tipID    uuid.UUID
	ahead    map[uuid.UUID]aheadEv
	learned  map[uuid.UUID]bool
	attempts int
	next     time.Time
	reported bool
}

// linked: the predecessor is the tip, was learned from a catch-up, or lies below the tip.
func (s *stream) linked(prev uuid.UUID, pos Position) bool {
	return prev == s.tipID || s.learned[prev] || !s.tip.Less(pos)
}

// lowest reports whether no event handled behind the gap lies below pos.
func (s *stream) lowest(pos Position) bool {
	for _, a := range s.ahead {
		if a.pos.Less(pos) {
			return false
		}
	}
	return true
}

// absorb moves the tip over every ahead event whose predecessor is now known. An event that carried no predecessor (the first of a later relay batch
// of a grouped queue) is held like the others and is taken only when nothing handled behind the gap lies below it, so it can never move the lower
// bound of an open gap.
func (s *stream) absorb() {
	for moved := true; moved; {
		moved = false
		for id, a := range s.ahead {
			byTip, byLearn := a.prev != uuid.Nil && a.prev == s.tipID, a.prev != uuid.Nil && s.learned[a.prev]
			if byTip || byLearn || a.prev == uuid.Nil && s.lowest(a.pos) {
				if s.tip.Less(a.pos) {
					s.tip, s.tipID = a.pos, id
				}
				delete(s.ahead, id)
				delete(s.learned, a.prev) // consumed: nothing keeps a learned id once the event behind it was absorbed
				moved = true
			}
		}
	}
	if len(s.ahead) == 0 {
		s.attempts, s.reported, s.learned = 0, false, nil
	}
}

func (s *stream) top() Position {
	to := s.tip
	for _, a := range s.ahead {
		if to.Less(a.pos) {
			to = a.pos
		}
	}
	return to
}

// observe records a handled delivery and says whether a catch-up is needed; unresolved is true once, when a gap used up its retries or overflowed.
func (w *watch) observe(now time.Time, queue string, ws uuid.UUID, id uuid.UUID, h PosHint) (sig CatchUpSignal, need, unresolved bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.st == nil {
		w.st = map[watchKey]*stream{}
	}
	k := watchKey{queue, h.Group, ws}
	s, seen := w.st[k]
	if !seen {
		if len(w.st) >= watchCap {
			for old := range w.st { // bounded: forget an arbitrary stream, it only costs one missed hint
				delete(w.st, old)
				break
			}
		}
		w.st[k] = &stream{tip: h.Position, tipID: id, ahead: map[uuid.UUID]aheadEv{}}
		return CatchUpSignal{}, false, false
	}
	sig = CatchUpSignal{Queue: queue, Workspace: ws, Group: h.Group}
	_, isAhead := s.ahead[id]
	switch {
	case id == s.tipID || isAhead:
	case !s.tip.Less(h.Position): // at or below the tip: late
		sig.Reason, sig.From, sig.To = ReasonReorder, h.Position, s.tip
		return sig, true, false
	case len(s.ahead) == 0 && (h.Prev == nil || s.linked(h.Prev.EventID, h.Prev.Position)),
		len(s.ahead) > 0 && h.Prev != nil && (h.Prev.EventID == s.tipID || s.learned[h.Prev.EventID]):
		s.tip, s.tipID = h.Position, id
		s.absorb()
	default: // an open gap holds every later delivery: the tip is its lower bound and stays
		a := aheadEv{pos: h.Position}
		if h.Prev != nil {
			a.prev = h.Prev.EventID
		}
		s.ahead[id] = a
		if len(s.ahead) > aheadCap {
			delete(w.st, k)
			return CatchUpSignal{}, false, true
		}
	}
	if len(s.ahead) == 0 || s.reported || now.Before(s.next) {
		return CatchUpSignal{}, false, false
	}
	if s.attempts >= gapRetries {
		s.reported = true
		return CatchUpSignal{}, false, true
	}
	s.attempts++
	s.next = now.Add(min(gapBackoff<<(s.attempts-1), gapBackoffTo))
	sig.Reason, sig.From, sig.To = ReasonGap, s.tip, s.top()
	return sig, true, false
}

// learn tells the watch that a catch-up delivered the event, so a gap is closed when the event is the missing predecessor of an event handled behind it
// (a catch-up feeds the rows of the range in position order, so what lies before the missing one was delivered first).
func (w *watch) learn(queue string, ws uuid.UUID, group string, id uuid.UUID) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.st[watchKey{queue, group, ws}]
	if s == nil || len(s.ahead) == 0 {
		return
	}
	wanted := false // only the missing predecessor of an event handled behind the gap closes it; an event that is itself behind the gap proves nothing
	for _, a := range s.ahead {
		wanted = wanted || a.prev == id
	}
	if _, behind := s.ahead[id]; !wanted || behind || id == s.tipID {
		return
	}
	if s.learned == nil || len(s.learned) >= aheadCap {
		s.learned = map[uuid.UUID]bool{}
	}
	s.learned[id] = true
	s.absorb()
}
