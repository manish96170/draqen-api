package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// moveBatch is the number of customers one UPDATE moves inside the archive transaction.
const moveBatch = 500

// ArchiveTier is archiveTier: customer.tier.manage. A tier that any customer row still names (live, archived, merged-away and soft-deleted ones: each could
// be restored onto it) needs move_customers_to, a live other tier: 422 move_customers_required without it. The doc (F14 4.2, 9.2) names no bound and no job,
// so the move is literal: in one transaction, live customers in id-ordered batches of moveBatch (each batch locks its rows in ascending id, bumps the
// version and returns them), soft-deleted ones by one UPDATE without events. Then the tier is archived and loses the default flag. Each moved live customer
// gets customer.updated (changed tier_id) and customer.tier_changed (the SLA rebase consumer needs it), staged after every write (audit.write is the last
// step, service_tier_lock.go); customer_tier.archived carries the count. COST (no bound: the doc names none): the transaction holds n row locks; per moved
// customer it retains one slim row (14 columns: no description, no financial column) and the events.Unit retains the two staged events until Seal, so memory
// grows linearly (about 2n envelopes; 100k customers is a long transaction and a few hundred MB). PENDING ALTERNATIVE for HANDOFF: a bulk job for tiers above
// N customers (an owner decision); staging per batch would not help, the Unit keeps the events and audit.write must follow every customer write. Lock order: service_tier_lock.go.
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
		if err := s.lockTiersAscending(ctx, tx, ws, in); err != nil { // both tier rows FOR UPDATE in ascending id order, whatever their roles
			return err
		}
		t, err := s.store.TierByRef(ctx, tx, ws, in.Ref, true)
		if err != nil {
			return err
		}
		if t.ArchivedAt != nil {
			return TierArchived()
		}
		moved, gone, err := s.moveAway(ctx, tx, ws, t, in.MoveTo)
		if err != nil {
			return err
		}
		out, err := s.store.TierArchive(ctx, tx, t)
		if err != nil {
			return err
		}
		if err = s.withDomains(ctx, tx, ws, moved); err != nil { // one grouped read for the whole move: every read comes before the first emit
			return err
		}
		for _, c := range moved { // streamed: one pair is built, staged and dropped at a time
			old := c
			old.TierID, old.Version = &t.ID, c.Version-1
			if err = emitAll(ctx, tx, []events.Event{EventCustomerUpdated(c, []string{"tier_id"}), EventTierChanged(old, c)}); err != nil {
				return err
			}
		}
		return emitAll(ctx, tx, []events.Event{EventTierArchived(out.ID, out.Version, len(moved)+gone)})
	})
}

// moveAway checks the target and moves the customers: the live ones (returned, for their events) and the soft-deleted ones (counted).
func (s *Service) moveAway(ctx context.Context, tx db.Tx, ws uuid.UUID, t TierRow, to *uuid.UUID) (moved []Customer, gone int, err error) {
	n, err := s.store.TierCustomerCount(ctx, tx, ws, t.ID)
	if err != nil {
		return nil, 0, err
	}
	if to == nil {
		if n > 0 {
			return nil, 0, MoveRequired()
		}
		return nil, 0, nil
	}
	if *to == t.ID {
		return nil, 0, fieldErr("move_customers_to", CodeTierUnavailable, "The target is the tier itself.")
	}
	target, err := s.store.TierByRef(ctx, tx, ws, to.String(), true)
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == apperr.CodeNotFound || err == nil && target.ArchivedAt != nil {
		return nil, 0, unprocessable("move_customers_to", CodeTierUnavailable, "customers.error.tier_unavailable", "The target tier does not exist or is archived.")
	}
	if err != nil {
		return nil, 0, err
	}
	for {
		batch, err := s.store.TierMoveBatch(ctx, tx, ws, t.ID, target.ID, moveBatch)
		if err != nil {
			return nil, 0, err
		}
		moved = append(moved, batch...)
		if len(batch) < moveBatch {
			break
		}
	}
	gone, err = s.store.TierMoveDeleted(ctx, tx, ws, t.ID, target.ID)
	return moved, gone, err
}
