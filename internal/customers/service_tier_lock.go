package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// lockTier takes the new tier of a customer write FOR SHARE BEFORE the customer row lock, so the lock order is tier row then customer row everywhere
// (archiveTier locks the tier FOR UPDATE and then moves its customers): an updater that held the customer and waited for the tier would deadlock with it.
// The decision itself (exists, not archived) is taken by checkTier on the locked row.
func (s *Service) lockTier(ctx context.Context, tx db.Tx, ws uuid.UUID, tier Field[*uuid.UUID]) error {
	if !tier.Set || tier.Val == nil {
		return nil
	}
	_, err := s.store.TierUsable(ctx, tx, ws, *tier.Val)
	return err
}
