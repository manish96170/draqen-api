package testkit

import (
	"context"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

var _ queue.Queue = (*Queue)(nil)

// Queue stores published messages and delivers them to Subscribe once; safe for concurrent use.
type Queue struct {
	mu        sync.Mutex
	published []queue.Message
	delivered int
	Acks      int
	Nacks     int
}

func (q *Queue) Publish(ctx context.Context, m ...queue.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.published = append(q.published, m...)
	return nil
}

// Published returns a snapshot of every published message.
func (q *Queue) Published() []queue.Message {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]queue.Message(nil), q.published...)
}

// Subscribe hands the pending messages of the named queue to h (nil = ack, error = nack), then blocks until ctx is done and returns its error.
func (q *Queue) Subscribe(ctx context.Context, name string, h queue.Handler, _ queue.SubOpts) error {
	q.mu.Lock()
	pending := append([]queue.Message(nil), q.published[q.delivered:]...)
	q.delivered = len(q.published)
	q.mu.Unlock()
	for _, m := range pending {
		if m.Queue != name {
			continue
		}
		ack := func() error { q.count(&q.Acks); return nil }
		nack := func(time.Duration) error { q.count(&q.Nacks); return nil }
		d := queue.Delivery{Message: m, Attempt: 1, Ack: ack, Nack: nack, Extend: func(time.Duration) error { return nil }}
		if err := h(ctx, d); err != nil {
			_ = d.Nack(0)
		} else {
			_ = d.Ack()
		}
	}
	<-ctx.Done()
	return ctx.Err()
}

func (q *Queue) count(p *int) { q.mu.Lock(); *p++; q.mu.Unlock() }

// SQS is the batch-send port fake: it records every entry and rejects the ids in Reject with a permanent failure.
type SQS struct {
	mu     sync.Mutex
	Reject map[string]bool
	sent   []queue.BatchEntry
}

func (s *SQS) SendBatch(ctx context.Context, _ string, entries []queue.BatchEntry) (queue.BatchResult, error) {
	if err := ctx.Err(); err != nil {
		return queue.BatchResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var res queue.BatchResult
	for _, e := range entries {
		if s.Reject[e.ID] {
			res.Failed = append(res.Failed, queue.BatchFailure{ID: e.ID, Code: "rejected"})
			continue
		}
		s.sent = append(s.sent, e)
	}
	return res, nil
}

// Sent returns the accepted entries in order.
func (s *SQS) Sent() []queue.BatchEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]queue.BatchEntry(nil), s.sent...)
}
