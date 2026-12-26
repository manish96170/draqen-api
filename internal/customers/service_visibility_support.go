package customers

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func (s *Service) queueVisibility(ctx context.Context, tx db.Tx, old, saved Customer, names []string) error {
	p := VisibilityPayload{CustomerID: saved.ID, FilterVersion: saved.VisibilityFilterVersion, Version: saved.Version, Causes: causesOf(names),
		Previous: VisibilitySettings{Mode: old.VisibilityMode, Filter: old.VisibilityFilter, HideLabelID: old.HideLabelID, AssigneeDisplay: old.AssigneeDisplay}}
	group := VisibilityRecomputeKind + ":" + saved.WorkspaceID.String() + ":" + saved.ID.String()
	// The dedupe key holds the customer version, so every save owns its job: a shared key would hand a second save the first save's job, whose payload
	// (versions, Previous) describes another change. GroupKey keeps the customer's jobs serial, oldest first. 13b: a job whose Version is below the
	// customer's current version still runs (its Previous is its own); the idempotency key of its events includes the version.
	_, err := s.enqueue()(ctx, tx, VisibilityRecomputeKind, p, jobs.JobOpts{DedupeKey: group + ":" + itoa(saved.Version), GroupKey: group})
	return err
}

func causesOf(names []string) []string {
	out := []string{}
	for _, n := range names {
		c := map[string]string{"visibility_mode": "customer_changed", "hide_label_id": "hide_label", "visibility_filter": "customer_filter"}[n]
		if c != "" && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func (s *Service) visLimits(ctx context.Context, q db.Querier, ws uuid.UUID) (VisibilityLimits, error) {
	l := VisibilityLimits{MaxFilterBytes: DefaultMaxFilterBytes, PreviewPerMinute: DefaultPreviewPerMinute, MaxPlanCost: DefaultMaxPlanCost}
	if s.opt.Settings == nil {
		return l, nil
	}
	got, err := s.opt.Settings.Limits(ctx, q, ws)
	if got.MaxFilterBytes > 0 {
		l.MaxFilterBytes = min(got.MaxFilterBytes, MaxFilterBytesCap)
	}
	if got.MaxPlanCost > 0 {
		l.MaxPlanCost = got.MaxPlanCost
	}
	if got.PreviewPerMinute > 0 {
		l.PreviewPerMinute = got.PreviewPerMinute
	}
	return l, err
}

func (s *Service) settingsFilter(ctx context.Context, q db.Querier, ws uuid.UUID, in SettingsPatch, lim VisibilityLimits) (json.RawMessage, error) {
	if !in.Filter.Set || len(in.Filter.Val) == 0 || bytes.Equal(bytes.TrimSpace(in.Filter.Val), []byte("null")) {
		return nil, nil
	}
	doc, err := s.ValidateVisibilityFilter(ctx, q, ws, in.Filter.Val, lim.MaxFilterBytes)
	if err != nil {
		return nil, err
	}
	return doc, s.requireFilterIDs(ctx, q, ws, doc)
}
