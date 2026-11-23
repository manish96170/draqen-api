package tenantkms

import (
	"context"
	"errors"
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

const maxCAS = 3

// mutate loads the company record under the lock, creates generation 1 when there is none and create is set (reads get ErrUnknownGen), applies fn (may be nil) and saves with
// compare-and-set. A conflict reloads and retries; a shredded record returns ErrShredded and nothing is written.
func (s *Service) mutate(ctx context.Context, p tenancy.Placement, create bool, fn func(*Record, string) error) (Record, error) {
	if p.WorkspaceID == uuid.Nil {
		return Record{}, ports.Invalid("tenantkms", "mutate", "workspace id")
	}
	kek, err := s.kek(p)
	if err != nil {
		return Record{}, err
	}
	if err := s.lock(ctx); err != nil {
		return Record{}, err
	}
	defer s.unlock()
	for range maxCAS {
		rec, err := s.cfg.Store.Load(ctx, p.WorkspaceID)
		if err != nil {
			return Record{}, ports.Sanitize("tenantkms", "Load", err)
		}
		if rec.Shredded {
			s.markShredded(p)
			return Record{}, ErrShredded
		}
		changed := false
		if len(rec.Wrapped) == 0 {
			if !create {
				return Record{}, ErrUnknownGen
			}
			if err := s.addGen(ctx, p, &rec, kek, 1); err != nil {
				return Record{}, err
			}
			changed = true
		}
		if fn != nil {
			if err := fn(&rec, kek); err != nil {
				return Record{}, err
			}
			changed = true
		}
		if !changed {
			return rec, nil
		}
		err = s.cfg.Store.Save(ctx, p.WorkspaceID, rec)
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return Record{}, ports.Sanitize("tenantkms", "Save", err)
		}
		return rec, nil
	}
	return Record{}, ports.Sanitize("tenantkms", "Save", ErrConflict)
}

func (s *Service) addGen(ctx context.Context, p tenancy.Placement, rec *Record, kek string, gen int) error {
	aad, err := Context{WorkspaceID: p.WorkspaceID, Purpose: ReservedPurpose, Gen: gen}.Encode()
	if err != nil {
		return err
	}
	plain, wrapped, err := s.cfg.Box.GenerateDEK(ctx, kek, aad)
	clear(plain)
	if err != nil {
		return ports.Sanitize("tenantkms", "GenerateDEK", err)
	}
	if rec.Wrapped == nil {
		rec.Wrapped = map[int][]byte{}
	}
	rec.Wrapped[gen], rec.Current, rec.KEK = wrapped, gen, kek
	return nil
}

// Rotate adds a new generation for new Seals and re-wraps every older wrapped key from the old KEK to the placement's KEK with
// keybox.Box.Rewrap, so stored content is never re-encrypted and old Sealed values stay readable. Nothing is saved on a partial failure.
func (s *Service) Rotate(ctx context.Context, p tenancy.Placement) (int, error) {
	rec, err := s.mutate(ctx, p, true, func(rec *Record, kek string) error {
		for g, w := range rec.Wrapped {
			aad, err := Context{WorkspaceID: p.WorkspaceID, Purpose: ReservedPurpose, Gen: g}.Encode()
			if err != nil {
				return err
			}
			nw, err := s.cfg.Box.Rewrap(ctx, rec.KEK, kek, w, aad)
			if err != nil {
				return ports.Sanitize("tenantkms", "Rewrap", err)
			}
			rec.Wrapped[g] = nw
		}
		return s.addGen(ctx, p, rec, kek, rec.Current+1)
	})
	if err != nil {
		return 0, err
	}
	return rec.Current, nil
}
