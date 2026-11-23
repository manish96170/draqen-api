package tenantkms

import (
	"context"
	"errors"
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Shred zeroes every wrapped key of the company, marks the record shredded (also when none existed, so no new key is ever created) and
// wipes the cached plain keys. Later Open, Seal, DataKey and Rotate return ErrShredded. It is idempotent and needs no KEK.
func (s *Service) Shred(ctx context.Context, p tenancy.Placement) error {
	if p.WorkspaceID == uuid.Nil {
		return ports.Invalid("tenantkms", "Shred", "workspace id")
	}
	if err := s.lock(ctx); err != nil {
		return err
	}
	defer s.unlock()
	for range maxCAS {
		rec, err := s.cfg.Store.Load(ctx, p.WorkspaceID)
		if err != nil {
			return ports.Sanitize("tenantkms", "Load", err)
		}
		for _, w := range rec.Wrapped {
			clear(w)
		}
		rec.Shredded, rec.Current = true, 0
		err = s.cfg.Store.Save(ctx, p.WorkspaceID, rec)
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return ports.Sanitize("tenantkms", "Save", err)
		}
		s.markShredded(p)
		return nil
	}
	return ports.Sanitize("tenantkms", "Save", ErrConflict)
}
