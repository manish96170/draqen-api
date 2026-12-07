package events

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

// blockerCap is how many unrelayed rows of a pass are remembered (a variable so a test can reduce it).
var blockerCap = handledCap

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
	// scan pass: cursor is the last position a catch-up scanned, independent of the tip; a pass that ran out of page budget resumes there. blocked holds the
	// unrelayed rows (not yet arrived) that this pass found, lowest first matters: the tip stays below the lowest one.
	cursor   Position
	scanning bool
	blocked  map[Position]bool
	// capped: more unrelayed rows than handledCap were found; capFrom is the lowest one not remembered, so the tip stays below it too.
	capped  bool
	capFrom Position
	// guard: sem holds one token while a catch-up call owns the stream; users counts the calls waiting or reading (such a stream is not evicted); epoch
	// counts the resets that make an older call stale. reach is the highest position the scan got to. dirty: a delivery landed behind the cursor, at
	// dirtyMin at the lowest (dirtyGen counts them); rows there may have become relayed since they were read.
	sem          chan struct{}
	users, epoch int
	reach        Position
	dirty        bool
	dirtyMin     Position
	dirtyGen     int
}

// markDirty makes the scan go back to p for the next call.
func (s *stream) markDirty(p Position) {
	if !s.dirty || p.Less(s.dirtyMin) {
		s.dirtyMin = p
	}
	s.dirty, s.dirtyGen = true, s.dirtyGen+1
}

// create makes the stream of k; the caller holds the lock. The watch is bounded: it forgets an unused stream first, which only costs one missed hint.
func (w *watch) create(k watchKey, tip, maxSeen Position) *stream {
	if w.st == nil {
		w.st = map[watchKey]*stream{}
	}
	if len(w.st) >= watchCap {
		w.evictOne()
	}
	s := &stream{tip: tip, maxSeen: maxSeen, sem: make(chan struct{}, 1)}
	s.reset()
	w.st[k] = s
	return s
}

func (s *stream) reset() {
	s.handled, s.next, s.since, s.backoff = map[Position]bool{}, time.Time{}, time.Time{}, gapBackoff
	s.restartPass()
}

// restartPass makes the next catch-up start again at the tip; a call that is under way is stale.
func (s *stream) restartPass() {
	s.cursor, s.scanning, s.blocked, s.capped, s.reach, s.dirty = Position{}, false, map[Position]bool{}, false, Position{}, false
	s.epoch++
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
		w.create(k, h.Position, h.Position)
		return CatchUpSignal{}, false, false
	}
	late := false
	if s.tip.Less(h.Position) && !s.handled[h.Position] {
		late = h.Less(s.maxSeen) // a hole is filled behind a newer event
		delete(s.blocked, h.Position)
		if s.scanning && h.Position.Less(s.cursor) { // a delivery lands below the scan cursor: the scan goes back to it
			s.markDirty(h.Position)
		}
		if len(s.handled) == 0 && !s.dirty && h.Prev != nil && h.Prev.Position == s.tip {
			s.tip, s.maxSeen = h.Position, h.Position // the next event of the chain directly after the tip: nothing in between
		} else {
			s.handled[h.Position] = true
			if s.maxSeen.Less(h.Position) {
				s.maxSeen = h.Position
			}
		}
	}
	unresolved = s.trim() > 0 // the oldest gap is given up
	if len(s.handled) == 0 && !s.dirty {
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
