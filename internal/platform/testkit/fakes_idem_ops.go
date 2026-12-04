package testkit

import (
	"bytes"
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/idempotency"
)

// Checkpoint validates now and stages the write on tx (a *Tx): it is applied only if the transaction commits and the claim generation is
// still the stored one at that moment, otherwise the whole transaction fails with ErrClaimLost. It also fails after the Emitter sealed tx.
func (s *Idempotency) Checkpoint(_ context.Context, tx db.Tx, c idempotency.Claim, index int, res []byte) error {
	ft, ok := tx.(*Tx)
	if !ok {
		return errors.New("testkit: Checkpoint needs a testkit.Tx")
	}
	if ft.Sealed() {
		return idempotency.ErrCheckpointAfterSeal
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take("checkpoint"); err != nil {
		return err
	}
	if _, err := s.owned(c); err != nil {
		return err
	}
	r := bytes.Clone(res)
	ft.Stage(func() (func(), error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		e, err := s.owned(c)
		if err != nil {
			return nil, err
		}
		switch {
		case index > len(e.checkpoints):
			return nil, idempotency.ErrCheckpointGap
		case index < len(e.checkpoints):
			if !bytes.Equal(e.checkpoints[index], r) {
				return nil, idempotency.ErrCheckpointConflict
			}
			return nil, nil
		}
		e.checkpoints = append(e.checkpoints, r)
		e.leaseUntil = s.now().Add(s.lease())
		return func() { e.checkpoints = e.checkpoints[:index] }, nil
	})
	return nil
}

func (s *Idempotency) finish(op string, c idempotency.Claim, st idempotency.Stored, to idemState) error {
	if !idempotency.ValidStatus(st.Status) {
		return idempotency.ErrInvalidStatus
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take(op); err != nil {
		return err
	}
	e, err := s.owned(c)
	if err != nil {
		return err
	}
	e.state, e.stored = to, cloneStored(st)
	if to == oversize {
		e.stored = idempotency.Stored{}
	}
	return nil
}

func (s *Idempotency) Withhold(_ context.Context, c idempotency.Claim, status int) error {
	return s.finish("withhold", c, idempotency.Stored{Status: status}, withheld)
}

func (s *Idempotency) Complete(_ context.Context, c idempotency.Claim, st idempotency.Stored) error {
	if len(st.Body) > maxStoredBody {
		return s.finish("complete", c, st, oversize)
	}
	return s.finish("complete", c, st, complete)
}

func (s *Idempotency) Release(_ context.Context, c idempotency.Claim) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.take("release"); err != nil {
		return err
	}
	e, err := s.owned(c)
	if err != nil {
		return err
	}
	if len(e.checkpoints) == 0 {
		delete(s.m, c.Key)
		return nil
	}
	e.leaseUntil = s.now()
	return nil
}
