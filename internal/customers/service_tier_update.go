package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// UpdateTier is updateTier: customer.tier.manage (workspace scope, so the decision never depends on the row). The key is immutable; expected_version is
// optional (a mismatch is 409 with the current tier when the actor may read customers, as listTiers would show it). is_default moves the default flag
// off the current default (RULE-2: at most one live default). A patch that changes nothing writes and emits nothing.
func (s *Service) UpdateTier(ctx context.Context, actor reqctx.Actor, in TierInput) (out TierView, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if in, err = ValidateTierUpdate(in); err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		out, err = s.updateTier(ctx, tx, actor, ws, in)
		return err
	})
	return out, err
}

func (s *Service) updateTier(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in TierInput) (TierView, error) {
	if err := s.authz.Require(ctx, actor, AtomTierManage, authz.Scope{}, false); err != nil {
		return TierView{}, err
	}
	if err := s.requireTierRead(ctx, actor); err != nil {
		return TierView{}, err
	}
	if err := s.store.LockTiers(ctx, tx, ws); err != nil {
		return TierView{}, err
	}
	old, err := s.store.TierByRef(ctx, tx, ws, in.Ref, true)
	if err != nil {
		return TierView{}, err
	}
	if old.ArchivedAt != nil {
		return TierView{}, TierArchived()
	}
	if in.Key != nil && *in.Key != old.Key {
		return TierView{}, fieldErr("key", CodeKeyImmutable, "The key cannot change after create.")
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion != old.Version {
		return TierView{}, s.tierConflict(ctx, tx, actor, old)
	}
	t, changed, err := s.mergeTier(ctx, tx, ws, old, in)
	if err != nil || len(changed) == 0 {
		if err != nil {
			return TierView{}, err
		}
		return s.oneTier(ctx, tx, actor, old)
	}
	var cleared *TierRow
	if t.IsDefault && !old.IsDefault {
		if cleared, err = s.store.TierClearDefault(ctx, tx, ws, t.ID); err != nil {
			return TierView{}, err
		}
	}
	if t, err = s.store.TierSave(ctx, tx, t); err != nil {
		return TierView{}, err
	}
	v, err := s.oneTier(ctx, tx, actor, t)
	if err != nil {
		return TierView{}, err
	}
	evs := []events.Event{}
	if cleared != nil {
		evs = append(evs, EventTierUpdated(tierSnap(*cleared), cleared.Version, []string{"is_default"}))
	}
	return v, emitAll(ctx, tx, append(evs, EventTierUpdated(tierSnap(t), t.Version, changed)))
}

// mergeTier copies the sent fields onto the locked row and returns the names that actually change.
func (s *Service) mergeTier(ctx context.Context, tx db.Tx, ws uuid.UUID, old TierRow, in TierInput) (TierRow, []string, error) {
	t, ch := old, []string{}
	mark := func(name string, did bool) {
		if did {
			ch = append(ch, name)
		}
	}
	if in.Name != nil && *in.Name != old.Name {
		t.Name = *in.Name
		mark("name", true)
	}
	mark("color", in.Color.Set && differs(old.Color, in.Color.Val))
	t.Color = orKeep(in.Color, old.Color)
	pol, cal := in.SLAPolicy.Set && differs(old.SLAPolicyID, in.SLAPolicy.Val), in.SLACalendar.Set && differs(old.SLACalendarID, in.SLACalendar.Val)
	if pol || cal {
		var np, nc *uuid.UUID
		if pol {
			np = in.SLAPolicy.Val
		}
		if cal {
			nc = in.SLACalendar.Val
		}
		if err := s.checkPins(ctx, tx, ws, np, nc); err != nil {
			return t, nil, err
		}
	}
	mark("sla_policy_id", pol)
	mark("sla_calendar_id", cal)
	t.SLAPolicyID, t.SLACalendarID = orKeep(in.SLAPolicy, old.SLAPolicyID), orKeep(in.SLACalendar, old.SLACalendarID)
	if in.IsDefault != nil && *in.IsDefault != old.IsDefault {
		t.IsDefault = *in.IsDefault
		mark("is_default", true)
	}
	if in.BeforeID != nil {
		k, err := s.sortKeyBefore(ctx, tx, ws, old.ID, in.BeforeID)
		if err != nil {
			return t, nil, err
		}
		t.SortKey = k
		mark("sort_key", true)
	}
	return t, ch, nil
}

// oneTier is the view of one row, the error before the element is touched.
func (s *Service) oneTier(ctx context.Context, tx db.Tx, actor reqctx.Actor, t TierRow) (TierView, error) {
	v, err := s.tierViews(ctx, tx, actor, []TierRow{t})
	if err != nil {
		return TierView{}, err
	}
	return v[0], nil
}

// tierConflict is the 409 of a stale expected_version: the current tier by the same projection as listTiers (the caller passed requireTierRead).
func (s *Service) tierConflict(ctx context.Context, tx db.Tx, actor reqctx.Actor, cur TierRow) error {
	v, err := s.oneTier(ctx, tx, actor, cur)
	if err != nil {
		return err
	}
	return TierVersionConflict(v)
}
