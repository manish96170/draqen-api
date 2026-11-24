package testkit

import (
	"context"
	"net/http"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

var (
	_ ratelimit.Store          = (*RLStore)(nil)
	_ ratelimit.OverrideSource = RLOverrides{}
	_ ratelimit.Multipliers    = RLMultiplier(0)
	_ router.UsageReader       = RLUsage{}
	_ router.RateGate          = (*RLGate)(nil)
)

// RLStore keeps no levels: Merge echoes each delta as the merged level (a batch id seen before echoes zero cost: a replay is not charged
// twice), AddUsage keeps the rows once per batch id. Err fails both. For real merge semantics use ratelimit/storetest.Mem.
type RLStore struct {
	mu   sync.Mutex
	Err  error
	Rows []ratelimit.UsageRow
	seen map[string]bool
}

func (s *RLStore) replay(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	was := s.seen[id]
	s.seen[id] = id != ""
	return was
}

func (s *RLStore) Merge(_ context.Context, ds []ratelimit.Delta) ([]ratelimit.Merged, error) {
	if s.Err != nil {
		return nil, s.Err
	}
	out := make([]ratelimit.Merged, len(ds))
	for i, d := range ds {
		if s.replay(d.Batch + "|" + d.Key.ID + "|" + d.Key.Dim) {
			d.Cost = 0
		}
		out[i] = ratelimit.Merged{Key: d.Key, Level: d.Cost}
	}
	return out, nil
}

func (s *RLStore) AddUsage(_ context.Context, r []ratelimit.UsageRow) error {
	if len(r) > 0 && r[0].Batch != "" && s.replay("u|"+r[0].Batch) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Err != nil {
		return s.Err
	}
	s.Rows = append(s.Rows, r...)
	return nil
}

// RLOverrides serves fixed rows (or the error).
type RLOverrides struct {
	Rows []ratelimit.Override
	Err  error
}

func (o RLOverrides) Overrides(context.Context, uuid.UUID) ([]ratelimit.Override, error) {
	return o.Rows, o.Err
}

// RLMultiplier is a fixed plan multiplier.
type RLMultiplier float64

func (m RLMultiplier) Multiplier(context.Context, uuid.UUID) (float64, error) { return float64(m), nil }

// RLUsage returns a fixed usage count or error (UsedChecked shape).
type RLUsage struct {
	N   int64
	Err error
}

func (u RLUsage) UsedChecked(context.Context, uuid.UUID, string, string) (int64, error) {
	return u.N, u.Err
}

// RLGate admits everything, or denies with Deny, and adds Headers.
type RLGate struct {
	Deny    error
	Headers http.Header
}

func (g *RLGate) Admit(context.Context, *router.Request) (router.Admission, error) {
	return router.Admission{Header: g.Headers}, g.Deny
}

func (g *RLGate) Settle(context.Context, *router.Request, router.Admission, int) http.Header {
	return nil
}
