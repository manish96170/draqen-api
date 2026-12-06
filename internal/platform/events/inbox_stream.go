package events

import (
	"time"

	"github.com/google/uuid"
)

type aheadEv struct {
	pos     Position
	prev    uuid.UUID // uuid.Nil: the event named no predecessor
	prevPos Position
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

// linked: the predecessor is the tip, was learned from a catch-up, or lies at or below the tip.
func (s *stream) linked(prev uuid.UUID, pos Position) bool {
	return prev == s.tipID || s.learned[prev] || !s.tip.Less(pos)
}

// accounted: the predecessor of a held event is known to be handled and chained below it (the tip, a learned event, or a position at or below the tip).
func (s *stream) accounted(a aheadEv) bool {
	return a.prev == s.tipID || s.learned[a.prev] || !s.tip.Less(a.prevPos)
}

// unresolved returns the lowest position of a predecessor that some held event waits for and that has not been seen (it is not the tip, learned,
// held itself, or below the tip). Nothing at or above it may become part of the contiguous prefix.
func (s *stream) unresolved() (low Position, any bool) {
	for _, a := range s.ahead {
		if a.prev == uuid.Nil || s.accounted(a) {
			continue
		}
		if _, held := s.ahead[a.prev]; held {
			continue
		}
		if !any || a.prevPos.Less(low) {
			low, any = a.prevPos, true
		}
	}
	return low, any
}

// absorb advances the tip over the held events that are contiguous from it, lowest first: the lowest held event is taken only when its predecessor is
// the tip or a learned event and no unseen predecessor lies below it. A held event whose own predecessor was learned but whose chain does not reach the
// tip (an earlier gap is still open) stays held and is never allowed to move the lower bound of that earlier gap. An event that named no predecessor
// (the first of a later relay batch of a grouped queue) is taken only when it is the lowest held event and nothing unseen lies below it.
func (s *stream) absorb() {
	for len(s.ahead) > 0 {
		var id uuid.UUID
		var a aheadEv
		for i, e := range s.ahead {
			if id == uuid.Nil || e.pos.Less(a.pos) {
				id, a = i, e
			}
		}
		low, open := s.unresolved()
		if open && !a.pos.Less(low) || a.prev != uuid.Nil && !s.accounted(a) {
			break
		}
		if s.tip.Less(a.pos) {
			s.tip, s.tipID = a.pos, id
		}
		delete(s.ahead, id)
		delete(s.learned, a.prev) // consumed: nothing keeps a learned id once the event behind it was absorbed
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
