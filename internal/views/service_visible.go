package views

import (
	"context"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) Get(ctx context.Context, a reqctx.Actor, id uuid.UUID) (View, error) {
	if err := s.authz.Require(ctx, a, "view.read", authz.Scope{}, false); err != nil {
		return View{}, err
	}
	return s.store.Get(ctx, a, id, false)
}

func (s *Service) List(ctx context.Context, a reqctx.Actor, p PageRequest) ([]View, error) {
	if err := s.authz.Require(ctx, a, "view.read", authz.Scope{}, false); err != nil {
		return nil, err
	}
	if err := pageOK(p); err != nil {
		return nil, err
	}
	return s.store.Visible(ctx, a, p)
}

func canEdit(v View, a reqctx.Actor) error {
	if v.WorkspaceID != a.WorkspaceID || v.OwnerID != a.UserID {
		return apperr.New(apperr.CodeForbidden, "")
	}
	return nil
}
