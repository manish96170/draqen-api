package testkit

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

var _ queue.Queue = (*Queue)(nil)

const maxAttempts = 3

type permanentErr struct{ error }

// Permanent marks a handler error as non-retryable: the delivery is acked and recorded in DeadLettered (queue.Permanent is a stub).
func Permanent(err error) error { return permanentErr{err} }

type pending struct {
	m       queue.Message
	attempt int
}

// Queue is an in-memory queue with per-queue pending lists. Subscribe delivers existing and later publications of its queue until ctx is
// done; a nack redelivers up to three attempts, then dead-letters; Permanent errors dead-letter at once. Safe for concurrent use;
// messages are copied on the way in and out.
type Queue struct {
	mu        sync.Mutex
	published []queue.Message
	pend      map[string][]pending
	wake      chan struct{}
	acks      int
	nacks     int
	dead      []queue.Message
}

func clone(m queue.Message) queue.Message { m.Payload = bytes.Clone(m.Payload); return m }

func (q *Queue) Publish(ctx context.Context, msgs ...queue.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pend == nil {
		q.pend = map[string][]pending{}
	}
	for _, m := range msgs {
		q.published = append(q.published, clone(m))
		q.pend[m.Queue] = append(q.pend[m.Queue], pending{clone(m), 1})
	}
	q.wakeAll()
	return nil
}

func (q *Queue) wakeAll() {
	if q.wake != nil {
		close(q.wake)
		q.wake = nil
	}
}

// Published returns a copy of every published message.
func (q *Queue) Published() []queue.Message {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]queue.Message, len(q.published))
	for i, m := range q.published {
		out[i] = clone(m)
	}
	return out
}

func (q *Queue) Acks() int { q.mu.Lock(); defer q.mu.Unlock(); return q.acks }

// WaitAcks blocks until at least n deliveries were settled as acked (a handler returning is not yet an ack: settle runs after it) and
// reports whether that happened within d.
func (q *Queue) WaitAcks(n int, d time.Duration) bool {
	for deadline := clock.System().Now().Add(d); ; time.Sleep(time.Millisecond) {
		if q.Acks() >= n {
			return true
		}
		if !clock.System().Now().Before(deadline) {
			return false
		}
	}
}

func (q *Queue) Nacks() int { q.mu.Lock(); defer q.mu.Unlock(); return q.nacks }

// DeadLettered returns a copy of the messages that were dead-lettered.
func (q *Queue) DeadLettered() []queue.Message {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]queue.Message, len(q.dead))
	for i, m := range q.dead {
		out[i] = clone(m)
	}
	return out
}

// next pops the next pending message of name, or returns a channel that closes on the next publication.
func (q *Queue) next(name string) (pending, <-chan struct{}, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if l := q.pend[name]; len(l) > 0 {
		q.pend[name] = l[1:]
		return l[0], nil, true
	}
	if q.wake == nil {
		q.wake = make(chan struct{})
	}
	return pending{}, q.wake, false
}

func (q *Queue) settle(p pending, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var perm permanentErr
	switch {
	case err == nil:
		q.acks++
	case errors.As(err, &perm) || p.attempt >= maxAttempts:
		q.acks++
		q.dead = append(q.dead, p.m)
	default:
		q.nacks++
		q.pend[p.m.Queue] = append(q.pend[p.m.Queue], pending{p.m, p.attempt + 1})
		q.wakeAll()
	}
}

// Subscribe blocks until ctx is done and returns its error; ctx is checked before every delivery.
func (q *Queue) Subscribe(ctx context.Context, name string, h queue.Handler, _ queue.SubOpts) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		p, wake, ok := q.next(name)
		if !ok {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-wake:
			}
			continue
		}
		d := queue.Delivery{Message: clone(p.m), Attempt: p.attempt, Extend: func(time.Duration) error { return nil },
			Ack: func() error { return nil }, Nack: func(time.Duration) error { return nil }}
		q.settle(p, h(ctx, d))
	}
}
