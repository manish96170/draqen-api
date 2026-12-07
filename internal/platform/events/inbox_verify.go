package events

import "time"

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
// ones were just fed; complete is true when the call reached the end of the range; failed is true when it ended on an error or a panic. The unrelayed rows
// found are kept as blockers (the lowest blockerCap; a higher one is covered by capFrom). The tip moves to the highest position such that every row at or
// below it is handled: just below the lowest blocker, or up to upTo when there is none. The cursor always moves to the end of what was read, however many
// blockers there are, but not past the lowest position a delivery reached behind it during the call (dirty): that pass stays unfinished and the next one reads
// there again. A finished pass is forgotten, so the next call starts again at the tip and sees rows that were marked since. A call that began before the
// stream was reset (epoch) changes nothing. Only a call that began after the dirty mark was set, at or below it, and did not fail clears it; until then the tip stays below it and the stream stays open.
func (w *watch) verify(s *stream, p *pass, rows []catchRow, upTo Position, complete, failed bool) (dropped int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if p.epoch != s.epoch {
		return 0
	}
	if upTo.Less(p.start) { // the range ends below where the scan stands: nothing was read
		upTo, complete = p.start, false
	}
	tip := s.tip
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
	if !failed && s.dirtyGen == p.gen && !s.dirtyMin.Less(p.start) { // the call began after the mark, at or below it, and read on from there
		s.dirty = false
	}
	s.advanceTip(upTo)
	for q := range s.handled {
		if !s.tip.Less(q) {
			delete(s.handled, q)
		}
	}
	if s.dirty && s.dirtyMin.Less(upTo) {
		upTo, complete = s.dirtyMin, false
	}
	moved := tip != s.tip || s.reach.Less(upTo)
	if s.reach.Less(upTo) {
		s.reach = upTo
	}
	s.cursor, s.scanning = upTo, !complete
	if !complete && !failed && moved { // real progress, not finished: the next delivery continues at once, without the back-off of a gap that does not move
		s.next, s.backoff = time.Time{}, gapBackoff
	}
	if complete {
		s.cursor, s.blocked, s.capped, s.reach = Position{}, map[Position]bool{}, false, Position{}
	}
	dropped = s.trim()
	if len(s.handled) == 0 && !s.dirty { // closed: no gap and no range waiting to be read
		s.reset()
	}
	return dropped
}

// advanceTip moves the tip to the highest position such that every row at or below it is handled: just below the lowest blocker or the dirty position, or
// up to upTo.
func (s *stream) advanceTip(upTo Position) {
	if !s.tip.Less(upTo) {
		return
	}
	next := upTo
	if len(s.blocked) > 0 || s.capped || s.dirty {
		next = Position{}
		low, set := s.capFrom, s.capped
		if len(s.blocked) > 0 {
			if l := lowest(s.blocked); !set || l.Less(low) {
				low, set = l, true
			}
		}
		if s.dirty && (!set || s.dirtyMin.Less(low)) { // rows from the dirty position on are not verified yet
			low = s.dirtyMin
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
