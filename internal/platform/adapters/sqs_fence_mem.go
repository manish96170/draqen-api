package adapters

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/events/eventqueue"
)

type memKey struct {
	ws uuid.UUID
	q  string
}

type memState struct {
	f       eventqueue.Fence
	token   int
	expires time.Time
	leased  bool
}

// MemFenceStore is an in-process fence store for tests and single-process development; production needs a store shared by every
// sender (a conditional write). It holds its state per instance.
type MemFenceStore struct {
	mu    sync.Mutex
	clk   clock.Clock
	seq   int
	state map[memKey]*memState
}

func NewMemFenceStore(clk clock.Clock) *MemFenceStore {
	return &MemFenceStore{clk: clk, state: map[memKey]*memState{}}
}

func less(a, b eventqueue.Fence) bool {
	if a.SyncID != b.SyncID {
		return a.SyncID < b.SyncID
	}
	if a.Seq != b.Seq {
		return a.Seq < b.Seq
	}
	return a.CreatedMicros < b.CreatedMicros
}

func (s *MemFenceStore) Acquire(_ context.Context, f eventqueue.Fence, ttl time.Duration) (fenceLease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now()
	k := memKey{f.Workspace, f.Queue}
	st := s.state[k]
	if st != nil {
		if st.leased && now.Before(st.expires) {
			return nil, ErrFenceBusy
		}
		same := !less(st.f, f) && !less(f, st.f)
		if less(f, st.f) || same && st.f.DedupeKey != f.DedupeKey {
			return nil, ErrFenceStale
		}
	}
	s.seq++
	s.state[k] = &memState{f: f, token: s.seq, expires: now.Add(ttl), leased: true}
	return &memLease{s: s, k: k, token: s.seq, exp: now.Add(ttl)}, nil
}

type memLease struct {
	s     *MemFenceStore
	k     memKey
	token int
	exp   time.Time
}

func (l *memLease) Expires() time.Time { return l.exp }

func (l *memLease) Release(context.Context) error {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	if st := l.s.state[l.k]; st != nil && st.token == l.token {
		st.leased = false
	}
	return nil
}
