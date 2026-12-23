package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// requireTierRead is THE read decision of the tiers, taken by ListTiers and by every tier write BEFORE it writes, so a response body (the written tier, a
// no-op, the `current` of a 409) can never disclose what ListTiers would refuse: some customer.read grant at all (a customer-scoped one counts, as for
// getCustomer and the list: tiers are workspace configuration, the counts are limited to the customers the grant reads), else 403.
func (s *Service) requireTierRead(ctx context.Context, actor reqctx.Actor) error {
	p, err := s.authz.Plan(ctx, actor, AtomRead)
	return denyAll(p, err)
}

// tierViews projects rows for the actor, by THE one function of the list, the writes and the body of a 409: customer_count is the number of customers
// the actor may read in the tier. The caller has passed requireTierRead.
func (s *Service) tierViews(ctx context.Context, q db.Querier, actor reqctx.Actor, rows []TierRow) ([]TierView, error) {
	counts, err := s.store.TierCounts(ctx, q, s.vis, actor)
	if err != nil {
		return nil, err
	}
	out := make([]TierView, 0, len(rows))
	for _, t := range rows {
		c := counts[t.ID]
		out = append(out, tierView(t, &c))
	}
	return out, nil
}

// ListTiers is listTiers: the live tiers in sort order, the archived ones too when asked. It needs customer.read.
func (s *Service) ListTiers(ctx context.Context, actor reqctx.Actor, includeArchived bool) (out TierList, err error) {
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	err = s.db.Read(reqctx.WithActor(ctx, actor), func(ctx context.Context, tx db.Querier) error {
		if err := s.requireTierRead(ctx, actor); err != nil {
			return err
		}
		rows, err := s.store.TiersList(ctx, tx, ws, includeArchived)
		if err != nil {
			return err
		}
		out.Nodes, err = s.tierViews(ctx, tx, actor, rows)
		return err
	})
	return out, err
}

// CreateTier is createTier: customer.tier.manage. The new tier goes last (or before before_id); is_default takes the default flag from the current
// default tier (RULE-2: one default), which gets its own customer_tier.updated.
func (s *Service) CreateTier(ctx context.Context, actor reqctx.Actor, in TierInput) (out TierView, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if in, err = ValidateTierCreate(in); err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		out, err = s.createTier(ctx, tx, actor, ws, in)
		return err
	})
	return out, err
}

func (s *Service) createTier(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in TierInput) (TierView, error) {
	if err := s.authz.Require(ctx, actor, AtomTierManage, authz.Scope{}, false); err != nil {
		return TierView{}, err
	}
	if err := s.requireTierRead(ctx, actor); err != nil {
		return TierView{}, err
	}
	if err := s.store.LockTiers(ctx, tx, ws); err != nil {
		return TierView{}, err
	}
	if err := s.checkPins(ctx, tx, ws, in.SLAPolicy.Val, in.SLACalendar.Val); err != nil {
		return TierView{}, err
	}
	id := s.newID()
	sk, err := s.sortKeyBefore(ctx, tx, ws, id, in.BeforeID)
	if err != nil {
		return TierView{}, err
	}
	var cleared *TierRow
	def := in.IsDefault != nil && *in.IsDefault
	if def {
		if cleared, err = s.store.TierClearDefault(ctx, tx, ws, id); err != nil {
			return TierView{}, err
		}
	}
	t, err := s.store.TierInsert(ctx, tx, TierRow{ID: id, WorkspaceID: ws, Key: *in.Key, Name: *in.Name, Color: in.Color.Val, SortKey: sk,
		SLAPolicyID: in.SLAPolicy.Val, SLACalendarID: in.SLACalendar.Val, IsDefault: def})
	if err != nil {
		return TierView{}, err
	}
	v, err := s.oneTier(ctx, tx, actor, t) // every read before the first emit (lock order: audit.write is the last step)
	if err != nil {
		return TierView{}, err
	}
	evs := []events.Event{}
	if cleared != nil {
		evs = append(evs, EventTierUpdated(tierSnap(*cleared), cleared.Version, []string{"is_default"}))
	}
	return v, emitAll(ctx, tx, append(evs, EventTierCreated(tierSnap(t), t.Version)))
}
