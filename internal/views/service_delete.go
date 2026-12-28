package views

import (
	"context"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) Delete(ctx context.Context, a reqctx.Actor, id uuid.UUID) error {
	if err := s.authz.Require(ctx, a, "view.delete", authz.Scope{}, false); err != nil {
		return err
	}
	v, err := s.store.Get(ctx, a, id, false)
	if err != nil {
		return err
	}
	if err = canEdit(v, a); err != nil {
		return err
	}
	if v.IsSystem {
		return systemImmutable()
	}
	if err := s.store.Delete(ctx, a, id); err != nil {
		return err
	}
	return s.emitAfterCommit(ctx, deleted(v))
}
