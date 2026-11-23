package tenantkms

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"github.com/google/uuid"
)

// Record is the stored key state of one company: wrapped data keys by generation. UNAPPROVED EXTRA (no spec text, owner question):
// the spec names no key store; U43 or a control-database adapter supplies the real one.
type Record struct {
	Version  int64 // compare-and-set token; 0 = not stored yet
	Shredded bool
	KEK      string // the KEK that wraps Wrapped
	Current  int
	Wrapped  map[int][]byte
}

// ErrConflict, Store and MemStore (with Snapshot) are UNAPPROVED EXTRAS (owner question). ErrConflict is returned by Store.Save when Version moved since Load.
var ErrConflict = errors.New("tenantkms: store version conflict")

// Store persists Records. Save succeeds only if rec.Version equals the stored version, and then stores Version+1.
type Store interface {
	Load(ctx context.Context, ws uuid.UUID) (Record, error)
	Save(ctx context.Context, ws uuid.UUID, rec Record) error
}

func (r Record) clone() Record {
	w := make(map[int][]byte, len(r.Wrapped))
	for g, b := range r.Wrapped {
		w[g] = slices.Clone(b)
	}
	r.Wrapped = w
	return r
}

// MemStore is an in-memory Store for tests and local runs. It copies on every call.
type MemStore struct {
	mu sync.Mutex
	m  map[uuid.UUID]Record
}

func (s *MemStore) Load(_ context.Context, ws uuid.UUID) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[ws].clone(), nil
}

func (s *MemStore) Save(_ context.Context, ws uuid.UUID, rec Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m[ws].Version != rec.Version {
		return ErrConflict
	}
	if s.m == nil {
		s.m = map[uuid.UUID]Record{}
	}
	rec = rec.clone()
	rec.Version++
	s.m[ws] = rec
	return nil
}

// Snapshot returns a copy of the stored record (tests). UNAPPROVED EXTRA (owner question).
func (s *MemStore) Snapshot(ws uuid.UUID) Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.m[ws].clone()
	r.Wrapped = maps.Clone(r.Wrapped)
	return r
}
