package testkit

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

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
