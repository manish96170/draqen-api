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

// join registers a call as a user of its stream, so the stream is not forgotten while the call is waiting or reading, and creates the stream when the
// watch has forgotten it (evicted since the signal was made), all in one critical section: every call of a stream shares one stream and one guard. A created
// stream knows nothing but the signal: its tip is from and nothing is handled above it, so the call reads the range as a plain catch-up.
func (w *watch) join(queue string, ws uuid.UUID, group string, from, to Position) *stream {
	w.mu.Lock()
	defer w.mu.Unlock()
	k := watchKey{queue, group, ws}
	s := w.st[k]
	if s == nil {
		s = w.create(k, from, to)
	}
	s.users++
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

// abandon ends the use of a call that did not run: its wait ended on its context or on the wait limit. Its range is kept whatever the stream looks like (even
// a scan that has not started, even a stream that was recreated since the signal): the next call starts reading at from at the latest (dirty), and the tip
// cannot pass it before. Nothing else retries: the delivery that raised the signal was handled, and the gap stays open until a later delivery signals again.
func (w *watch) abandon(s *stream, from Position) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s.users--
	s.markDirty(from)
}

// drop ends a use of the stream.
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
// reached behind it since (rows there may have become relayed) or to the start of an abandoned call, else from. The holder of the guard calls it.
func (w *watch) begin(s *stream, from Position) (start Position, p *pass) {
	w.mu.Lock()
	defer w.mu.Unlock()
	start = from
	if s.scanning && from.Less(s.cursor) {
		start = s.cursor
	}
	if s.dirty && s.dirtyMin.Less(start) {
		start = s.dirtyMin
	}
	return start, &pass{epoch: s.epoch, gen: s.dirtyGen, start: start}
}
