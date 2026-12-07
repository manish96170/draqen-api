package events

import "github.com/google/uuid"

// pass identifies one catch-up pass over a stream. Only the pass that holds a stream's active token may read the cursor and blockers and write them back.
type pass struct {
	_  byte // not zero-sized: every pass has its own address
	to Position
}

// follow is a further catch-up call for the range that signals refused while a pass was under way and the pass did not cover.
type follow struct {
	ok       bool
	from, to Position
}

// begin starts a catch-up that was signalled for (tip) from and returns where it reads: the cursor of an unfinished pass, else the tip. It refuses (ok false)
// while another call of the same stream is under way: two calls sharing one cursor and one blocker set could otherwise let the later one move the tip over a
// blocker that only the earlier one had seen. The caller hands the token back to verify.
func (w *watch) begin(queue string, ws uuid.UUID, group string, from, to Position) (start Position, p *pass, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.st[watchKey{queue, group, ws}]
	if s == nil {
		return from, nil, true
	}
	if s.active != nil {
		if !s.rerun || s.rerunTo.Less(to) { // remember the widest refused range: the pass in flight ends with a follow-up for it
			s.rerun, s.rerunTo = true, to
		}
		return from, nil, false
	}
	if s.rerun && !to.Less(s.rerunTo) { // this call covers what was refused
		s.rerun = false
	}
	s.active = &pass{to: to}
	if s.scanning && from.Less(s.cursor) {
		return s.cursor, s.active, true
	}
	return from, s.active, true
}

// takeRerun ends the memory of a refused range and returns the follow-up for it. Even a range inside what the finished call was asked for needs one: the call
// may have read before rows of it were marked.
func (s *stream) takeRerun(covered Position) follow {
	if !s.rerun {
		return follow{}
	}
	s.rerun = false
	to := s.rerunTo
	if to.Less(covered) {
		to = covered
	}
	return follow{true, s.tip, to}
}
