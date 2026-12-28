package views

import (
	"context"
	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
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
	var out View
	err = s.tx.InTx(ctx, a, func(ctx context.Context, tx db.Tx, emit events.Emitter) error {
		out, err = s.store.Restore(ctx, tx, a, id, limitFor(v.Scope))
		if err != nil {
			return err
		}
		return emit.Emit(ctx, restored(out))
	})
	return out, err
}
