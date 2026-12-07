package events

import (
	"context"

	"github.com/google/uuid"
)

// A catch-up call owns its stream from begin to the end of verify: one call at a time reads and writes the cursor and the blockers. A call that finds the
// stream busy waits for the guard (enter honours its context), then runs its own pass over its own range; nothing is refused, handed on or queued.

// pass is what a call remembers of the stream at its begin.
type pass struct {
	epoch, gen int      // the stream's reset count and dirty count; a reset in between makes the call stale
	start      Position // where the call reads from
}

// join finds the stream of a call and counts the call as a user, so the stream is not forgotten while the call is waiting or reading. nil: no stream.
func (w *watch) join(queue string, ws uuid.UUID, group string) *stream {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.st[watchKey{queue, group, ws}]
	if s != nil {
		s.users++
	}
	return s
}

// enter waits for the guard of a joined stream; on an error the caller has not got it and calls drop.
func (w *watch) enter(ctx context.Context, s *stream) error {
	select {
	case s.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// leave gives the guard back and ends the use.
func (w *watch) leave(s *stream) {
	<-s.sem
	w.drop(s)
}

// drop ends a use of the stream without the guard.
func (w *watch) drop(s *stream) {
	w.mu.Lock()
	s.users--
	w.mu.Unlock()
}

// evictOne forgets one stream that nobody uses: it only costs one missed hint. The caller holds the lock.
func (w *watch) evictOne() {
	for old, s := range w.st {
		if s.users == 0 {
			delete(w.st, old)
			return
		}
	}
}

// begin returns where a call that was signalled for rows after from reads: the cursor of an unfinished pass, lowered to the lowest position a delivery
// reached behind it since (rows there may have become relayed), else from. A nil stream has no state. The holder of the guard calls it.
func (w *watch) begin(s *stream, from Position) (start Position, p *pass) {
	if s == nil {
		return from, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	start = from
	if s.scanning && from.Less(s.cursor) {
		start = s.cursor
		if s.dirty && s.dirtyMin.Less(start) {
			start = s.dirtyMin
		}
		if start.Less(from) {
			start = from
		}
	}
	return start, &pass{epoch: s.epoch, gen: s.dirtyGen, start: start}
}
