package events

import (
	"time"

	"github.com/google/uuid"
)

func lowest(m map[Position]bool) (low Position) {
	first := true
	for p := range m {
		if first || p.Less(low) {
			low, first = p, false
		}
	}
	return low
}

// verify applies what one catch-up call read: rows are the stream's rows after the start position up to upTo (inclusive) in position order, the relayed
// ones were just fed; complete is true when the call reached the end of the range; failed is true when it ended on an error. The unrelayed rows found are
// kept as blockers (the lowest handledCap; a higher one is covered by capFrom). The tip moves to the highest position such that every row at or below it is
// handled: just below the lowest blocker, or up to upTo when there is none. The cursor always moves to the end of what was read, however many blockers
// there are. An unfinished pass keeps its cursor and blockers for the next call; a finished one is forgotten, so the next call starts again at the tip and
// sees rows that were marked since. A call whose pass was invalidated meanwhile (a delivery below the cursor restarted it) changes nothing.
func (w *watch) verify(queue string, ws uuid.UUID, group string, p *pass, rows []catchRow, upTo Position, complete, failed bool) (dropped int, more bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.st[watchKey{queue, group, ws}]
	if s == nil || p == nil || s.active != p {
		return 0, s != nil && p != nil && s.active == nil && s.pending // a stale call changes nothing; a pending range still needs a call
	}
	s.active = nil
	for _, r := range rows {
		if !s.tip.Less(r.pos) {
			continue
		}
		if r.relayed {
			s.handled[r.pos] = true
			delete(s.blocked, r.pos)
		} else if !s.handled[r.pos] {
			if len(s.blocked) >= blockerCap { // too many blockers to remember: the tip stays below this one, the scan goes on
				if !s.capped {
					s.capped, s.capFrom = true, r.pos
				}
				continue
			}
			s.blocked[r.pos] = true
		}
	}
	s.advanceTip(upTo)
	for q := range s.handled {
		if !s.tip.Less(q) {
			delete(s.handled, q)
		}
	}
	s.cursor, s.scanning = upTo, !complete
	if !complete && !failed { // the pass made progress and is not finished: the next delivery continues it at once, without the back-off of a gap that does not move
		s.next, s.backoff = time.Time{}, gapBackoff
	}
	if complete {
		s.cursor, s.blocked, s.capped = Position{}, map[Position]bool{}, false
	}
	dropped = s.trim()
	if len(s.handled) == 0 {
		s.reset()
	}
	if complete && !failed && p.pending && p.gen == s.refusals { // the call began after the last refusal and read all of its range
		s.pending = false
	}
	return dropped, s.pending && !failed
}

// advanceTip moves the tip to the highest position such that every row at or below it is handled: just below the lowest blocker, or up to upTo.
func (s *stream) advanceTip(upTo Position) {
	if !s.tip.Less(upTo) {
		return
	}
	next := upTo
	if len(s.blocked) > 0 || s.capped {
		next = Position{}
		low := s.capFrom
		if len(s.blocked) > 0 {
			if l := lowest(s.blocked); !s.capped || l.Less(low) {
				low = l
			}
		}
		for p := range s.handled {
			if p.Less(low) && next.Less(p) {
				next = p
			}
		}
	}
	if s.tip.Less(next) {
		s.tip = next
	}
}

// trim keeps at most handledCap handled positions: the oldest gap is given up (the tip jumps to the lowest handled position) and the pass restarts.
func (s *stream) trim() (dropped int) {
	for len(s.handled) > handledCap {
		s.tip = lowest(s.handled)
		delete(s.handled, s.tip)
		s.restartPass()
		dropped++
	}
	return dropped
}
