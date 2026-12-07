package events

import "github.com/google/uuid"

// pass identifies one catch-up pass over a stream. Only the pass that holds a stream's active token may read the cursor and blockers and write them back.
type pass struct {
	_       byte // not zero-sized: every pass has its own address
	pending bool // the pass began while a refused range was pending
	gen     int  // the refusal count at its begin
}

// begin starts a catch-up call that was signalled for (from, to] and returns where and up to where it reads. It refuses (ok false) while another call of
// the same stream is under way: two calls sharing one cursor and one blocker set could otherwise let the later one move the tip over a blocker only the
// earlier one had seen. A refused range is not lost: it is kept on the stream (pending) as a high-water mark, and every call that begins while it is pending
// reads up to it, the first one after each refusal from the tip (rows may have become relayed behind the cursor). Else the call resumes at the cursor of an
// unfinished pass, or at from. The caller hands the token back to verify.
func (w *watch) begin(queue string, ws uuid.UUID, group string, from, to Position) (start, upTo Position, p *pass, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.st[watchKey{queue, group, ws}]
	if s == nil {
		return from, to, nil, true
	}
	if s.active != nil {
		if !s.pending || s.pendingTo.Less(to) {
			s.pending, s.pendingTo = true, to
		}
		s.refusals++
		return from, to, nil, false
	}
	if s.pending {
		if s.rescanned != s.refusals {
			s.restartPass()
			s.rescanned, from = s.refusals, s.tip
		}
		if to.Less(s.pendingTo) {
			to = s.pendingTo
		}
	}
	s.active = &pass{pending: s.pending, gen: s.refusals}
	if s.scanning && from.Less(s.cursor) {
		return s.cursor, to, s.active, true
	}
	return from, to, s.active, true
}
