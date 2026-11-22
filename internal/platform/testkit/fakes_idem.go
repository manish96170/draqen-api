package testkit

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

var _ idempotency.Store = (*Idempotency)(nil)

type idemKey struct {
	ws         uuid.UUID
	kind, id   string
	scope, key string
}

type idemState int

const (
	inProgress idemState = iota
	resumable
	complete
	withheld
)

type idemEntry struct {
	hash        []byte
	state       idemState
	stored      idempotency.Stored
	checkpoints [][]byte
}

// Idempotency is a deterministic in-memory claim store keyed by workspace, credential, scope and key. Checkpoints take effect when the
// fake tx commits, like the real store. Fail injects a one-shot error for an operation name ("begin", "checkpoint", "withhold", "complete", "release").
type Idempotency struct {
	mu   sync.Mutex
	m    map[idemKey]*idemEntry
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

func k(ws uuid.UUID, c idempotency.CredentialRef, scope, key string) idemKey {
	return idemKey{ws, c.Kind, c.ID, scope, key}
}

func conflict(code apperr.Code) error { return &apperr.Error{Code: code, Status: http.StatusConflict} }

var errNoClaim = errors.New("testkit: no owned idempotency claim")

func (s *Idempotency) Begin(_ context.Context, ws uuid.UUID, c idempotency.CredentialRef, scope, key string, hash []byte) (idempotency.Handle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take("begin"); err != nil {
		return idempotency.Handle{}, err
	}
	if s.m == nil {
		s.m = map[idemKey]*idemEntry{}
	}
	e, ok := s.m[k(ws, c, scope, key)]
	if !ok {
		s.m[k(ws, c, scope, key)] = &idemEntry{hash: append([]byte(nil), hash...)}
		return idempotency.Handle{}, nil
	}
	switch {
	case !bytes.Equal(e.hash, hash):
		return idempotency.Handle{}, conflict(apperr.CodeIdempotencyKeyReuse)
	case e.state == inProgress:
		return idempotency.Handle{}, conflict(apperr.CodeRequestInProgress)
	case e.state == resumable:
		e.state = inProgress
		return idempotency.Handle{Checkpoints: append([][]byte(nil), e.checkpoints...)}, nil
	}
	st := e.stored
	return idempotency.Handle{Replay: &st}, nil
}

func (s *Idempotency) Checkpoint(_ context.Context, tx db.Tx, ws uuid.UUID, c idempotency.CredentialRef, scope, key string, index int, res []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take("checkpoint"); err != nil {
		return err
	}
	e := s.m[k(ws, c, scope, key)]
	if e == nil || e.state != inProgress {
		return errNoClaim
	}
	if index > len(e.checkpoints) {
		return errors.New("testkit: checkpoint gap")
	}
	r := append([]byte(nil), res...)
	tx.OnCommit(func(context.Context) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if index == len(e.checkpoints) {
			e.checkpoints = append(e.checkpoints, r)
		}
	})
	return nil
}

func (s *Idempotency) finish(op string, ws uuid.UUID, c idempotency.CredentialRef, scope, key string, st idempotency.Stored, to idemState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take(op); err != nil {
		return err
	}
	e := s.m[k(ws, c, scope, key)]
	if e == nil || e.state != inProgress {
		return errNoClaim
	}
	e.state, e.stored = to, st
	return nil
}

func (s *Idempotency) Withhold(_ context.Context, ws uuid.UUID, c idempotency.CredentialRef, scope, key string, status int) error {
	return s.finish("withhold", ws, c, scope, key, idempotency.Stored{Status: status}, withheld)
}

func (s *Idempotency) Complete(_ context.Context, ws uuid.UUID, c idempotency.CredentialRef, scope, key string, st idempotency.Stored) error {
	return s.finish("complete", ws, c, scope, key, st, complete)
}

func (s *Idempotency) Release(_ context.Context, ws uuid.UUID, c idempotency.CredentialRef, scope, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take("release"); err != nil {
		return err
	}
	e := s.m[k(ws, c, scope, key)]
	if e == nil || e.state != inProgress {
		return errNoClaim
	}
	if len(e.checkpoints) == 0 {
		delete(s.m, k(ws, c, scope, key))
		return nil
	}
	e.state = resumable
	return nil
}
