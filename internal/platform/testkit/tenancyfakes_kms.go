package testkit

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
	"github.com/manish96170/draqen-api/internal/platform/tenantkms"
)

// KMS is a NON-cryptographic Provider for tests: Seal copies the bytes and binds workspace, purpose and generation.
type KMS struct {
	mu       sync.Mutex
	gen      map[uuid.UUID]int
	shredded map[uuid.UUID]bool
}

func (k *KMS) cur(ws uuid.UUID) (int, error) {
	if k.shredded[ws] {
		return 0, tenantkms.ErrShredded
	}
	return k.gen[ws] + 1, nil
}

func (k *KMS) DataKey(_ context.Context, p tenancy.Placement, gen int) (tenantkms.Key, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.cur(p.WorkspaceID); err != nil {
		return tenantkms.Key{}, err
	}
	return tenantkms.Key{Gen: gen, Bytes: []byte(p.WorkspaceID.String())}, nil
}

func (k *KMS) Seal(_ context.Context, p tenancy.Placement, purpose string, pt []byte) (tenantkms.Sealed, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	g, err := k.cur(p.WorkspaceID)
	return tenantkms.Sealed{WorkspaceID: p.WorkspaceID, Purpose: purpose, Gen: g, Data: slices.Clone(pt)}, err
}

func (k *KMS) Open(_ context.Context, p tenancy.Placement, purpose string, s tenantkms.Sealed) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.cur(p.WorkspaceID); err != nil {
		return nil, err
	}
	if s.WorkspaceID != p.WorkspaceID || s.Purpose != purpose {
		return nil, errors.New("testkit: kms context mismatch")
	}
	return slices.Clone(s.Data), nil
}

func (k *KMS) Rotate(_ context.Context, p tenancy.Placement) (int, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.cur(p.WorkspaceID); err != nil {
		return 0, err
	}
	if k.gen == nil {
		k.gen = map[uuid.UUID]int{}
	}
	k.gen[p.WorkspaceID]++
	return k.gen[p.WorkspaceID] + 1, nil
}

func (k *KMS) Shred(_ context.Context, p tenancy.Placement) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.shredded == nil {
		k.shredded = map[uuid.UUID]bool{}
	}
	k.shredded[p.WorkspaceID] = true
	return nil
}
