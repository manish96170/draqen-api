package lifecycle

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Get reads one workflow: the row, its usage and the live document, and with withDraft the open draft. Needs workflow.read; a missing or
// foreign workflow is 404.
func (s *Service) Get(ctx context.Context, q db.Querier, actor reqctx.Actor, wf uuid.UUID, withDraft bool) (View, error) {
	if err := s.d.Authz.Require(ctx, actor, "workflow.read", authz.Scope{}, true); err != nil {
		return View{}, err
	}
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, q, ws, wf, withDraft)
}

func (s *Service) view(ctx context.Context, q db.Querier, ws, wf uuid.UUID, withDraft bool) (View, error) {
	row, found, err := s.d.Store.Row(ctx, q, ws, wf, false)
	if err != nil {
		return View{}, err
	}
	if !found {
		return View{}, apperr.NotFound("workflow")
	}
	v := View{Row: row}
	if v.Usage, err = s.d.Store.Usage(ctx, q, ws, wf); err != nil {
		return View{}, err
	}
	doc, info, err := s.d.Live.Live(ctx, q, ws, wf)
	if err != nil {
		return View{}, err
	}
	if info.Found {
		v.Live = &doc
	}
	if !withDraft {
		return v, nil
	}
	d, ok, err := s.d.Store.Draft(ctx, q, ws, wf)
	if err != nil {
		return View{}, err
	}
	if ok {
		v.Draft = &d
	}
	return v, nil
}
