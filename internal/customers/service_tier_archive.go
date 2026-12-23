package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ArchiveTier is archiveTier: customer.tier.manage. A tier that customers still name (any customer row, archived and soft-deleted ones included, since
// each could be restored onto it) needs move_customers_to, a live other tier: 422 move_customers_required without it. The customers move in the same
// transaction (version bump), then the tier is archived and loses the default flag; customer_tier.archived carries the moved count. Lock order: the tier
// advisory lock, the tier rows (archived one first, then the target), then the customer rows by the one UPDATE; the customer writers take the tier FOR SHARE
// before their row lock, so the orders agree.
func (s *Service) ArchiveTier(ctx context.Context, actor reqctx.Actor, in ArchiveTierInput) error {
	if in.Ref == "" || len(in.Ref) > 255 {
		return fieldErr("tier_id", "invalid", "A uuid or a key.")
	}
	return s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		if err := s.authz.Require(ctx, actor, AtomTierManage, authz.Scope{}, false); err != nil {
			return err
		}
		if err := s.store.LockTiers(ctx, tx, ws); err != nil {
			return err
		}
		t, err := s.store.TierByRef(ctx, tx, ws, in.Ref, true)
		if err != nil {
			return err
		}
		if t.ArchivedAt != nil {
			return TierArchived()
		}
		moved, err := s.moveAway(ctx, tx, ws, t, in.MoveTo)
		if err != nil {
			return err
		}
		out, err := s.store.TierArchive(ctx, tx, t)
		if err != nil {
			return err
		}
		return emitAll(ctx, tx, eventsOf(EventTierArchived(out.ID, out.Version, moved)))
	})
}

// moveAway checks the target and moves the customers; it returns how many moved.
func (s *Service) moveAway(ctx context.Context, tx db.Tx, ws uuid.UUID, t TierRow, to *uuid.UUID) (int, error) {
	n, err := s.store.TierCustomerCount(ctx, tx, ws, t.ID)
	if err != nil {
		return 0, err
	}
	if to == nil {
		if n > 0 {
			return 0, MoveRequired()
		}
		return 0, nil
	}
	if *to == t.ID {
		return 0, fieldErr("move_customers_to", CodeTierUnavailable, "The target is the tier itself.")
	}
	target, err := s.store.TierByRef(ctx, tx, ws, to.String(), true)
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == apperr.CodeNotFound || err == nil && target.ArchivedAt != nil {
		return 0, unprocessable("move_customers_to", CodeTierUnavailable, "customers.error.tier_unavailable", "The target tier does not exist or is archived.")
	}
	if err != nil {
		return 0, err
	}
	return s.store.TierMoveCustomers(ctx, tx, ws, t.ID, target.ID)
}
