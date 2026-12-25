package customers

import (
	"errors"

	"context"
	"github.com/manish96170/draqen-api/internal/platform/apperr"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// lockTierRow is step 2 of the lock order for a customer create: the tier row the create will use (the named one, or the default) is read FOR SHARE now, before the
// creators' advisory lock (step 3), so a tier writer that holds the row and then wants the creators' lock cannot meet it in a cycle. build re-reads the same row.
func (s *Service) lockTierRow(ctx context.Context, tx db.Tx, ws uuid.UUID, named *uuid.UUID) error {
	if named != nil {
		return s.checkTier(ctx, tx, ws, *named)
	}
	_, err := s.store.DefaultTier(ctx, tx, ws)
	return err
}

// lockTiersAscending locks the archived tier and the move target FOR UPDATE in ascending id order (a missing one is left to the checks that follow).
func (s *Service) lockTiersAscending(ctx context.Context, tx db.Tx, ws uuid.UUID, in ArchiveTierInput) error {
	if in.MoveTo == nil {
		return nil
	}
	src, err := s.store.TierByRef(ctx, tx, ws, in.Ref, false)
	if err != nil {
		return nil // the main path reports the missing tier
	}
	ids := sortIDs([]uuid.UUID{src.ID, *in.MoveTo})
	for _, id := range ids {
		if _, err := s.store.TierByRef(ctx, tx, ws, id.String(), true); err != nil && !isTierMissing(err) {
			return err
		}
	}
	return nil
}

func isTierMissing(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == apperr.CodeNotFound
}
