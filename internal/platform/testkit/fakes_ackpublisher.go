package testkit

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

var _ events.AckPublisher = (*AckPublisher)(nil)

// AckPublisher is the in-memory transport of the ordered relay (events.ModeFencedPG): it acknowledges every message unless its dedupe key is in
// Reject (an entry the transport refused, nothing is accepted behind it, like a FIFO queue) or Err is set (an unknown outcome: nothing is acknowledged
// although the messages are recorded as possibly accepted in Maybe). A resend of an accepted dedupe key is absorbed, like the FIFO dedupe window.
type AckPublisher struct {
	mu     sync.Mutex
	Err    error
	Reject map[string]bool
	Sent   []events.Dispatch
	Maybe  []events.Dispatch
	seen   map[string]bool
}

func (*AckPublisher) DeliveryMode() string { return events.ModeFencedPG }

// Publish is not used by the relay in this mode and refuses, so a caller cannot mistake it for an acknowledged send.
func (*AckPublisher) Publish(context.Context, ...events.Dispatch) error {
	return events.ErrUnsafePublisher
}

func (p *AckPublisher) PublishAcked(_ context.Context, msgs ...events.Dispatch) ([]bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	acked := make([]bool, len(msgs))
	if p.Err != nil {
		p.Maybe = append(p.Maybe, msgs...)
		return acked, p.Err
	}
	if p.seen == nil {
		p.seen = map[string]bool{}
	}
	for i, m := range msgs {
		if p.Reject[m.DedupeKey] {
			return acked, events.ErrNoRoute // any error: the rest of the call is unsent
		}
		if !p.seen[m.DedupeKey] {
			p.seen[m.DedupeKey] = true
			p.Sent = append(p.Sent, m)
		}
		acked[i] = true
	}
	return acked, nil
}
