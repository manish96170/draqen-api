package events

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	watchCap      = 10000 // streams kept
	handledCap    = 1000  // positions known handled above the tip, per stream
	gapBackoff    = 2 * time.Second
	gapBackoffMax = time.Minute
	gapMaxAge     = time.Hour
)

// watch is the consumer's hint store, per (queue, workspace, group). The rule set is small on purpose:
//   - tip is the highest position P such that every row of the stream with a position <= P is known handled;
//   - handled holds the positions above the tip that this process knows were handled (bounded);
//   - maxSeen is the highest position delivered;
//   - the stream is open (a gap may exist) exactly while handled is not empty;
//   - only the authoritative rows of Postgres (verify) move the tip over more than the one event that directly follows it by its prev hint. The relay's prev
//     link and the first sight of a stream are hints: they raise a catch-up, never prove contiguity.
//
// It is in memory and lost on a restart (the first event seen becomes the tip), and it never decides whether a message is handled.
type watch struct {
	mu sync.Mutex
	st map[watchKey]*stream
}

type watchKey struct {
	queue, group string
	ws           uuid.UUID
}

type stream struct {
	tip, maxSeen Position
	handled      map[Position]bool
	next, since  time.Time
	backoff      time.Duration
}

func (s *stream) reset() {
	s.handled, s.next, s.since, s.backoff = map[Position]bool{}, time.Time{}, time.Time{}, gapBackoff
}

// catchRow is a row of the outbox that routes to the stream, as read by a catch-up. relayed rows were fed through Deliver, so they are handled; an
// unrelayed row exists but has not arrived (in flight, waiting for a resend): it blocks the tip until its delivery is seen.
type catchRow struct {
	pos     Position
	relayed bool
}

// observe records a delivery that was handled. It says whether a catch-up (From exclusive to To inclusive) is needed, and unresolved is true when a gap
// was given up (older than gapMaxAge, or more than handledCap positions waiting behind it).
func (w *watch) observe(now time.Time, queue string, ws uuid.UUID, h PosHint) (sig CatchUpSignal, need, unresolved bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.st == nil {
		w.st = map[watchKey]*stream{}
	}
	k := watchKey{queue, h.Group, ws}
	s := w.st[k]
	if s == nil {
		if len(w.st) >= watchCap {
			for old := range w.st { // bounded: forget an arbitrary stream, it only costs one missed hint
				delete(w.st, old)
				break
			}
		}
		s = &stream{tip: h.Position, maxSeen: h.Position}
		s.reset()
		w.st[k] = s
		return CatchUpSignal{}, false, false
	}
	late := false
	if s.tip.Less(h.Position) && !s.handled[h.Position] {
		late = h.Less(s.maxSeen) // a hole is filled behind a newer event
		if len(s.handled) == 0 && h.Prev != nil && h.Prev.Position == s.tip {
			s.tip, s.maxSeen = h.Position, h.Position // the next event of the chain directly after the tip: nothing in between
		} else {
			s.handled[h.Position] = true
			if s.maxSeen.Less(h.Position) {
				s.maxSeen = h.Position
			}
		}
	}
	if len(s.handled) > handledCap { // the oldest gap is given up
		s.tip = lowest(s.handled)
		delete(s.handled, s.tip)
		unresolved = true
	}
	if len(s.handled) == 0 {
		return CatchUpSignal{}, false, unresolved
	}
	if s.since.IsZero() {
		s.since = now
	} else if now.Sub(s.since) > gapMaxAge {
		s.tip = s.maxSeen
		s.reset()
		return CatchUpSignal{}, false, true
	}
	if !late && now.Before(s.next) {
		return CatchUpSignal{}, false, unresolved
	}
	s.next, s.backoff = now.Add(s.backoff), min(2*s.backoff, gapBackoffMax)
	sig = CatchUpSignal{Queue: queue, Workspace: ws, Group: h.Group, Reason: ReasonGap, From: s.tip, To: s.maxSeen}
	if late {
		sig.Reason = ReasonReorder
	}
	return sig, true, unresolved
}

func lowest(m map[Position]bool) (low Position) {
	first := true
	for p := range m {
		if first || p.Less(low) {
			low, first = p, false
		}
	}
	return low
}

// verify applies what a catch-up read: rows are the stream's rows in (From, To] in position order (relayed ones were just fed). The tip moves to the
// last row such that every row up to it is handled; an unrelayed row that has not arrived stops it. Positions at or below the tip are forgotten. The
// stream is closed again when nothing handled is left above the tip.
func (w *watch) verify(queue string, ws uuid.UUID, group string, rows []catchRow) (dropped int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.st[watchKey{queue, group, ws}]
	if s == nil {
		return 0
	}
	for _, r := range rows {
		if r.relayed && s.tip.Less(r.pos) {
			s.handled[r.pos] = true
		}
	}
	for _, r := range rows {
		if !s.tip.Less(r.pos) {
			continue
		}
		if !s.handled[r.pos] {
			break
		}
		s.tip = r.pos
	}
	for p := range s.handled {
		if !s.tip.Less(p) {
			delete(s.handled, p)
		}
	}
	for len(s.handled) > handledCap {
		s.tip = lowest(s.handled)
		delete(s.handled, s.tip)
		dropped++
	}
	if len(s.handled) == 0 {
		s.reset()
	}
	return dropped
}
