package teamtypes

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Read is getTeamIssueTypes: the bindings of the team in picker order (position, then type id), enabled and disabled. Needs workflow.read on
// the team; a team the caller may not read is 404 so existence does not leak.
func (s *Service) Read(ctx context.Context, q db.Querier, actor reqctx.Actor, team uuid.UUID) (View, error) {
	if err := s.d.Authz.Require(ctx, actor, AtomRead, authz.Scope{TeamID: team}, true); err != nil {
		return View{}, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, q, ws, team, false)
}

func (s *Service) view(ctx context.Context, q db.Querier, ws, team uuid.UUID, lock bool) (View, error) {
	t, err := s.d.Store.Team(ctx, q, ws, team, lock)
	if errors.Is(err, ErrTeamNotFound) {
		return View{}, apperr.NotFound("team")
	}
	if err != nil {
		return View{}, err
	}
	rows, err := s.d.Store.Rows(ctx, q, ws, team)
	if err != nil {
		return View{}, err
	}
	mode, err := s.d.Mode.TransitionMode(ctx, q, ws, team)
	if err != nil {
		return View{}, err
	}
	return toView(team, t, mode, rows), nil
}

func toView(team uuid.UUID, t Team, mode string, rows []Row) View {
	v := View{TeamID: team, DefaultWorkflowID: t.DefaultWorkflowID, TransitionMode: mode, Version: t.Version, Items: make([]Item, len(rows))}
	for i, r := range rows {
		v.Items[i] = Item{IssueTypeID: r.IssueTypeID, WorkflowID: r.WorkflowID, Enabled: r.Enabled, Position: r.Position,
			DefaultTemplateID: r.DefaultTemplateID, SLAPolicyID: r.SLAPolicyID}
	}
	return v
}
