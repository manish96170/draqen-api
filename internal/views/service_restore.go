package views

import (
	"context"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) Restore(ctx context.Context, a reqctx.Actor, id uuid.UUID) (View, error) {
	if err := s.authz.Require(ctx, a, "view.delete", authz.Scope{}, false); err != nil {
		return View{}, err
	}
	v, err := s.store.Get(ctx, a, id, true)
	if err != nil {
		return View{}, err
	}
	if err = canEdit(v, a); err != nil {
		return View{}, err
	}
	if v.IsSystem {
		return View{}, systemImmutable()
	}
	out, err := s.store.Restore(ctx, a, id, limitFor(v.Scope))
	if err != nil {
		return View{}, err
	}
	if err := s.emitAfterCommit(ctx, restored(out)); err != nil {
		return View{}, err
	}
	return out, nil
}
