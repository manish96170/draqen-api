package testkit

import (
	"bytes"
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

var _ idempotency.Store = (*Idempotency)(nil)

const (
	maxStoredBody = 64 << 10
	keyTTL        = 24 * time.Hour
	defaultLease  = 30 * time.Second
)

type idemState int

const (
	inProgress idemState = iota
	complete
	withheld
	oversize
)

type idemEntry struct {
	hash        []byte
	state       idemState
	gen         int64
	leaseUntil  time.Time
	expires     time.Time
	stored      idempotency.Stored
	checkpoints [][]byte
}

// Idempotency is a deterministic in-memory store with the lease and fencing protocol of the real one. Clock drives lease and 24 h expiry
// (nil: time stands still, so leases never expire); Lease defaults to 30 s. Checkpoints are staged on the fake Tx and take effect only when
// it commits. Everything stored or returned is copied. Fail injects a one-shot error per operation name. Safe for concurrent use.
type Idempotency struct {
	Clock *Clock
	Lease time.Duration

	mu   sync.Mutex
	m    map[idempotency.Key]*idemEntry
	fail map[string]error
}

func (s *Idempotency) Fail(op string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail == nil {
		s.fail = map[string]error{}
	}
	s.fail[op] = err
}

func (s *Idempotency) take(op string) error {
	err := s.fail[op]
	delete(s.fail, op)
	return err
}

func (s *Idempotency) now() time.Time {
	if s.Clock == nil {
		return time.Time{}
	}
	return s.Clock.Now()
}

func (s *Idempotency) lease() time.Duration {
	if s.Lease > 0 {
		return s.Lease
	}
	return defaultLease
}

func apiErr(code apperr.Code) error { return &apperr.Error{Code: code, Status: http.StatusConflict} }

func cloneStored(st idempotency.Stored) idempotency.Stored {
	st.Body = bytes.Clone(st.Body)
	st.ChunkResults = bytes.Clone(st.ChunkResults)
	if st.Headers != nil {
		h := make(map[string]string, len(st.Headers))
		for k, v := range st.Headers {
			h[k] = v
		}
		st.Headers = h
	}
	return st
}

func cloneAll(in [][]byte) [][]byte {
	out := make([][]byte, len(in))
	for i, b := range in {
		out[i] = bytes.Clone(b)
	}
	return out
}

func (s *Idempotency) Begin(_ context.Context, k idempotency.Key, hash []byte) (idempotency.Handle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take("begin"); err != nil {
		return idempotency.Handle{}, err
	}
	if s.m == nil {
		s.m = map[idempotency.Key]*idemEntry{}
	}
	now := s.now()
	e, ok := s.m[k]
	if ok && s.Clock != nil && !now.Before(e.expires) {
		delete(s.m, k)
		ok = false
	}
	if !ok {
		s.m[k] = &idemEntry{hash: bytes.Clone(hash), gen: 1, leaseUntil: now.Add(s.lease()), expires: now.Add(keyTTL)}
		return idempotency.Handle{Claim: idempotency.Claim{Key: k, Gen: 1}}, nil
	}
	switch {
	case !bytes.Equal(e.hash, hash):
		return idempotency.Handle{}, apiErr(apperr.CodeIdempotencyKeyReuse)
	case e.state == withheld || e.state == oversize:
		return idempotency.Handle{}, apiErr(apperr.CodeReplayUnavailable)
	case e.state == complete:
		st := cloneStored(e.stored)
		return idempotency.Handle{Replay: &st}, nil
	case now.Before(e.leaseUntil):
		return idempotency.Handle{}, apiErr(apperr.CodeRequestInProgress)
	}
	e.gen++
	e.leaseUntil = now.Add(s.lease())
	return idempotency.Handle{Claim: idempotency.Claim{Key: k, Gen: e.gen}, Checkpoints: cloneAll(e.checkpoints)}, nil
}

// owned returns the entry when c is still the live owner (generation equal, in progress), else ErrClaimLost. The caller holds s.mu.
func (s *Idempotency) owned(c idempotency.Claim) (*idemEntry, error) {
	e := s.m[c.Key]
	if e == nil || e.state != inProgress || e.gen != c.Gen {
		return nil, idempotency.ErrClaimLost
	}
	return e, nil
}

func (s *Idempotency) Extend(_ context.Context, c idempotency.Claim) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take("extend"); err != nil {
		return err
	}
	e, err := s.owned(c)
	if err == nil {
		e.leaseUntil = s.now().Add(s.lease())
	}
	return err
}
