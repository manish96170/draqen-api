package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// VisibilityAPI is the visibility part of the customer interface (handlers: F14-U-13 http).
type VisibilityAPI interface {
	SaveSettings(ctx context.Context, actor reqctx.Actor, in SettingsPatch) (SettingsResult, error)
	PreviewSettings(ctx context.Context, actor reqctx.Actor, in SettingsPatch) (SettingsPreview, error)
}

var _ VisibilityAPI = (*Service)(nil)

func (s *Service) requireVisibility(ctx context.Context, actor reqctx.Actor, id uuid.UUID) error {
	d, err := s.authz.Can(ctx, actor, AtomVisibilityManage, rowScope(id))
	return notFoundUnless(d, err)
}

func (s *Service) mayManageVisibility(ctx context.Context, actor reqctx.Actor) error {
	p, err := s.authz.Plan(ctx, actor, AtomVisibilityManage)
	return denyAll(p, err)
}

// SaveSettings is updateCustomerSettings (F14 8.9, RULE-49..52): customer.visibility.manage on the customer. LOCK ORDER (service_tier_lock.go): the customer row
// FOR UPDATE (step 4) decides the state, then the hide label FOR KEY SHARE (4b), the write, and events, audit and the job last. An unchanged patch is a
// no-op: no version, no event, no audit, no job. filter_version moves only when the filter changed. The scope cache is dropped after the commit.
func (s *Service) SaveSettings(ctx context.Context, actor reqctx.Actor, in SettingsPatch) (out SettingsResult, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if err = validateSettingsPatch(in); err != nil {
		return out, err
	}
	var changed *Customer
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		changed = nil
		out, err = s.saveSettings(ctx, tx, actor, ws, in, &changed)
		return err
	})
	if err == nil && changed != nil && s.opt.Scopes != nil {
		s.opt.Scopes.Invalidate(changed.WorkspaceID, changed.ID)
	}
	return out, err
}

func (s *Service) saveSettings(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in SettingsPatch, changed **Customer) (SettingsResult, error) {
	if err := s.mayManageVisibility(ctx, actor); err != nil {
		return SettingsResult{}, err
	}
	seen, err := s.authorizeWith(ctx, tx, actor, ws, in.Ref, s.requireVisibility)
	if err != nil {
		return SettingsResult{}, err
	}
	lim, err := s.visLimits(ctx, tx, ws)
	if err != nil {
		return SettingsResult{}, err
	}
	filter, err := s.settingsFilter(ctx, tx, ws, in, lim)
	if err != nil {
		return SettingsResult{}, err
	}
	old, err := s.store.GetForUpdate(ctx, tx, ws, seen.ID.String())
	if err != nil {
		return SettingsResult{}, err
	}
	if old.ID != seen.ID || s.requireVisibility(ctx, actor, old.ID) != nil {
		return SettingsResult{}, NotFound()
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion != old.Version {
		return SettingsResult{}, s.conflict(ctx, tx, actor, old.ID.String())
	}
	if old.MergedInto != nil {
		return SettingsResult{}, Merged()
	}
	next := mergeSettings(old, in, filter)
	fchanged := !sameJSON(old.VisibilityFilter, next.VisibilityFilter)
	names := changedSettings(old, next, fchanged)
	if len(names) == 0 {
		v, err := s.respond(ctx, tx, actor, old)
		return SettingsResult{Customer: v}, err
	}
	res, err := s.persistSettings(ctx, tx, actor, old, next, fchanged, names, lim)
	if err == nil {
		c := next
		*changed = &c
	}
	return res, err
}

func (s *Service) persistSettings(ctx context.Context, tx db.Tx, actor reqctx.Actor, old, next Customer, fchanged bool, names []string, lim VisibilityLimits) (SettingsResult, error) {
	ws := old.WorkspaceID
	if next.HideLabelID != nil && !sameUUID(old.HideLabelID, next.HideLabelID) {
		ok, err := s.store.LabelKeyShare(ctx, tx, ws, *next.HideLabelID)
		if err != nil {
			return SettingsResult{}, err
		}
		if !ok {
			return SettingsResult{}, LabelNotFound()
		}
	}
	var cost *FilterCost
	if fchanged && len(next.VisibilityFilter) > 0 {
		c, err := s.filterCost(ctx, tx, ws, old.ID, next.VisibilityFilter, lim.MaxPlanCost)
		if err != nil {
			return SettingsResult{}, err
		}
		if c.Level == CostRefused {
			return SettingsResult{}, FilterTooExpensive(c.EstimatedRows)
		}
		cost = &c
	}
	est := 0
	if fchanged || !sameUUID(old.HideLabelID, next.HideLabelID) { // a mode or display change flips nothing for the org shape, and needs no compiler
		var err error
		if est, _, err = s.flipCount(ctx, tx, actor, old, next); err != nil {
			return SettingsResult{}, err
		}
	}
	bump := 0
	if fchanged {
		bump = 1
	}
	saved, err := s.store.SaveVisibility(ctx, tx, next, bump)
	if err != nil {
		return SettingsResult{}, err
	}
	v, err := s.respond(ctx, tx, actor, saved) // every read before the first emit
	if err != nil {
		return SettingsResult{}, err
	}
	if err = s.queueVisibility(ctx, tx, old, saved, names); err != nil {
		return SettingsResult{}, err
	}
	if err := s.auditSettings(ctx, tx, old, next); err != nil {
		return SettingsResult{}, err
	}
	ev := EventVisibilityChanged(VisibilityChange{CustomerID: saved.ID, Mode: saved.VisibilityMode, FilterChanged: fchanged, HideLabelID: saved.HideLabelID,
		AssigneeDisplay: saved.AssigneeDisplay, SettingsChanged: names, AffectedEstimate: est})
	return SettingsResult{Customer: v, FilterCost: cost}, emitAll(ctx, tx, []events.Event{ev})
}
