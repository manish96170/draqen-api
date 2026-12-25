package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// PreviewSettings is previewCustomerSettings: a dry run that never writes, audits or emits. The counts cover only issues the actor may read (no elevated
// read under security levels), bounded by PreviewCap, for the org viewer shape; a preview of a mode flip reports its size in affected_estimate only
// through the filter and hide label flips. At most PreviewPerMinute previews a minute per member (429).
func (s *Service) PreviewSettings(ctx context.Context, actor reqctx.Actor, in SettingsPatch) (out SettingsPreview, err error) {
	if err = staffOnly(actor); err != nil {
		return out, err
	}
	if err = validateSettingsPatch(in); err != nil {
		return out, err
	}
	ws, err := wsOf(actor)
	if err != nil {
		return out, err
	}
	err = s.db.WithTx(reqctx.WithActor(ctx, actor), db.TxOptions{ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		out, err = s.preview(ctx, tx, actor, ws, in)
		return err
	})
	return out, err
}

func (s *Service) preview(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, in SettingsPatch) (SettingsPreview, error) {
	if err := s.mayManageVisibility(ctx, actor); err != nil {
		return SettingsPreview{}, err
	}
	seen, err := s.authorizeWith(ctx, tx, actor, ws, in.Ref, s.requireVisibility)
	if err != nil {
		return SettingsPreview{}, err
	}
	lim, err := s.visLimits(ctx, tx, ws)
	if err != nil {
		return SettingsPreview{}, err
	}
	if ok, wait := s.previews.allow(actor.UserID, lim.PreviewPerMinute, clock.From(ctx).Now()); !ok {
		return SettingsPreview{}, previewRateLimited(wait)
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion != seen.Version {
		return SettingsPreview{}, s.conflict(ctx, tx, actor, seen.ID.String())
	}
	filter, err := s.settingsFilter(ctx, tx, ws, in, lim)
	if err != nil {
		return SettingsPreview{}, err
	}
	next := mergeSettings(seen, in, filter)
	if in.HideLabelID.Set && in.HideLabelID.Val != nil {
		if missing, err := s.store.MissingIDs(ctx, tx, ws, "labels", []uuid.UUID{*in.HideLabelID.Val}); err != nil {
			return SettingsPreview{}, err
		} else if len(missing) > 0 {
			return SettingsPreview{}, LabelNotFound()
		}
	}
	out := SettingsPreview{FilterCost: FilterCost{Level: CostOK}}
	if !sameJSON(seen.VisibilityFilter, next.VisibilityFilter) && len(next.VisibilityFilter) > 0 {
		if out.FilterCost, err = s.filterCost(ctx, tx, ws, seen.ID, next.VisibilityFilter, lim.MaxPlanCost); err != nil {
			return out, err
		}
	}
	if out.MemberCount, err = s.store.MemberCount(ctx, tx, ws, seen.ID); err != nil {
		return out, err
	}
	if out.FilterCost.Level == CostRefused {
		return out, FilterTooExpensive(out.FilterCost.EstimatedRows)
	}
	return s.fillFlips(ctx, tx, actor, seen, next, out)
}

func (s *Service) fillFlips(ctx context.Context, tx db.Querier, actor reqctx.Actor, old, next Customer, out SettingsPreview) (SettingsPreview, error) {
	if sameJSON(old.VisibilityFilter, next.VisibilityFilter) && sameUUID(old.HideLabelID, next.HideLabelID) {
		return out, nil // neither side differs for the org shape
	}
	from, to, err := s.sides(ctx, tx, old, next)
	if err != nil {
		return out, err
	}
	hidden, c1, err := s.store.PreviewCount(ctx, tx, s.vis, actor, old.WorkspaceID, old.ID, from, to)
	if err != nil {
		return out, err
	}
	shown, c2, err := s.store.PreviewCount(ctx, tx, s.vis, actor, old.WorkspaceID, old.ID, to, from)
	if err != nil {
		return out, err
	}
	out.NewlyHidden, out.NewlyVisible, out.Capped = hidden, shown, c1 || c2
	out.AffectedEstimate = min(hidden+shown, PreviewCap)
	return out, nil
}

// flipCount is the affected_estimate of a save: the same bounded counts as the preview.
func (s *Service) flipCount(ctx context.Context, tx db.Querier, actor reqctx.Actor, old, next Customer) (int, bool, error) {
	p, err := s.fillFlips(ctx, tx, actor, old, next, SettingsPreview{})
	return p.AffectedEstimate, p.Capped, err
}

// sides compiles the filter of both settings (a nil filter is no condition). Without a compiler a stored filter cannot be evaluated: fail closed.
func (s *Service) sides(ctx context.Context, q db.Querier, old, next Customer) (from, to VisSide, err error) {
	from.HideLabel, to.HideLabel = old.HideLabelID, next.HideLabelID
	if len(old.VisibilityFilter) > 0 {
		if from.Filter, err = s.compile(ctx, q, old, old.VisibilityFilter); err != nil {
			return from, to, err
		}
	}
	if len(next.VisibilityFilter) > 0 {
		to.Filter, err = s.compile(ctx, q, next, next.VisibilityFilter)
	}
	return from, to, err
}
