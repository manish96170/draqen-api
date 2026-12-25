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
	key := VisibilityRecomputeKind + ":" + saved.WorkspaceID.String() + ":" + saved.ID.String()
	_, err := s.enqueue()(ctx, tx, VisibilityRecomputeKind, p, jobs.JobOpts{DedupeKey: key, GroupKey: key})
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
	l := VisibilityLimits{MaxFilterBytes: DefaultMaxFilterBytes, PreviewPerMinute: DefaultPreviewPerMinute}
	if s.opt.Settings == nil {
		return l, nil
	}
	got, err := s.opt.Settings.Limits(ctx, q, ws)
	if got.MaxFilterBytes > 0 {
		l.MaxFilterBytes = got.MaxFilterBytes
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
	return s.ValidateVisibilityFilter(ctx, q, ws, in.Filter.Val, lim.MaxFilterBytes)
}
