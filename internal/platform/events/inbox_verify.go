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

// resumeFrom is where a catch-up that was signalled for (tip) from starts reading: the cursor of an unfinished pass, else the tip.
func (w *watch) resumeFrom(queue string, ws uuid.UUID, group string, from Position) Position {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s := w.st[watchKey{queue, group, ws}]; s != nil && s.scanning && from.Less(s.cursor) {
		return s.cursor
	}
	return from
}

// verify applies what one catch-up call read: rows are the stream's rows after the resume position up to upTo (inclusive) in position order, the relayed
// ones were just fed; complete is true when the call reached the end of the range. The unrelayed rows found are kept as blockers. The tip moves to the
// highest position such that every row at or below it is handled: just below the lowest blocker, or up to upTo when there is none. An unfinished pass keeps
// its cursor and blockers for the next call; a finished one is forgotten, so the next call starts again at the tip and sees rows that were marked since.
func (w *watch) verify(queue string, ws uuid.UUID, group string, rows []catchRow, upTo Position, complete bool) (dropped int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.st[watchKey{queue, group, ws}]
	if s == nil {
		return 0
	}
	stop := len(rows)
	for i, r := range rows {
		if !s.tip.Less(r.pos) {
			continue
		}
		if r.relayed {
			s.handled[r.pos] = true
			delete(s.blocked, r.pos)
		} else if !s.handled[r.pos] {
			if len(s.blocked) >= handledCap { // too many blockers to remember: this call ends before the row and the next resumes at it
				stop = i
				break
			}
			s.blocked[r.pos] = true
		}
	}
	if stop < len(rows) {
		complete, upTo = false, s.cursor
		if stop > 0 {
			upTo = rows[stop-1].pos
		}
		if upTo.Less(s.tip) {
			upTo = s.tip
		}
	}
	s.advanceTip(upTo)
	for p := range s.handled {
		if !s.tip.Less(p) {
			delete(s.handled, p)
		}
	}
	s.cursor, s.scanning = upTo, !complete
	if !complete { // the pass made progress and is not finished: the next delivery continues it at once, without the back-off of a gap that does not move
		s.next, s.backoff = time.Time{}, gapBackoff
	}
	if complete {
		s.cursor, s.blocked = Position{}, map[Position]bool{}
	}
	dropped = s.trim()
	if len(s.handled) == 0 {
		s.reset()
	}
	return dropped
}

// advanceTip moves the tip to the highest position such that every row at or below it is handled: just below the lowest blocker, or up to upTo.
func (s *stream) advanceTip(upTo Position) {
	if !s.tip.Less(upTo) {
		return
	}
	next := upTo
	if len(s.blocked) > 0 {
		next = Position{}
		low := lowest(s.blocked)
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
