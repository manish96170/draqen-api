//go:build dbtest

package lockorder

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgconn"
)

// stats are honest counters of what ran: iterations, transactions that began and committed, lock waits where the peer was observed blocked
// behind this side (syncWaits: at the sync-id allocation; overlapped: iterations with one), and per SQLSTATE error counts.
type stats struct {
	iterations, begun, committed, waits, syncWaits, overlapped atomic.Int64
	mu                                                         sync.Mutex
	errs                                                       map[string]int
}

func (s *stats) fail(err error) {
	code := "other"
	if errors.Is(err, context.Canceled) {
		code = "canceled-after-peer-failure"
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		code = pe.Code
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.errs == nil {
		s.errs = map[string]int{}
	}
	s.errs[code]++
}

func (s *stats) failures() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for k, c := range s.errs {
		if k != "canceled-after-peer-failure" {
			n += c
		}
	}
	return n
}
