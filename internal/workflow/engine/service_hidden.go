package engine

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) hiddenRows(ctx context.Context, q db.Querier, v view, team uuid.UUID) ([]HiddenRow, error) {
	if x, ok := s.cache.get(v.ws, v.epoch, "hidden", team.String()); ok {
		return x.([]HiddenRow), nil
	}
	rows, err := s.d.Repo.Visibility(ctx, q, v.ws, team)
	if err != nil {
		return nil, err
	}
	s.cache.put(v.ws, v.epoch, v.gen, rows, "hidden", team.String())
	return rows, nil
}

func (s *Service) hidden(ctx context.Context, q db.Querier, v view, actor reqctx.Actor, team uuid.UUID) (map[uuid.UUID]struct{}, error) {
	out := map[uuid.UUID]struct{}{}
	if isSystem(actor) {
		return out, nil
	}
	rows, err := s.hiddenRows(ctx, q, v, team)
	if err != nil || len(rows) == 0 {
		return out, err
	}
	h, err := s.holdings(ctx, q, v.ws, actor.UserID, team)
	if err != nil {
		return nil, err
	}
	if h.MemberType == "" {
		h.MemberType = string(actor.MemberType)
	}
	for _, r := range rows {
		if h.holds(r.Subject) {
			out[r.StatusID] = struct{}{}
		}
	}
	return out, nil
}

// HiddenStatusIDs is the set of statuses status_visibility hides from the actor in the team (pickers, columns, filters; RULE-14). A status
// is hidden when any of its rows matches the actor: the everyone row, one of the actor's roles or groups, or the actor's member type.
func (s *Service) HiddenStatusIDs(ctx context.Context, q db.Querier, actor reqctx.Actor, team uuid.UUID) (map[uuid.UUID]struct{}, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return nil, err
	}
	v, err := s.view(ctx, q, ws)
	if err != nil {
		return nil, err
	}
	return s.hidden(ctx, q, v, actor, team)
}
