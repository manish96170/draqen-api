package customers

import (
	"context"
	"slices"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func orKeep[T any](f Field[T], cur T) T {
	if f.Set {
		return f.Val
	}
	return cur
}

// apply merges the patch into the locked row, checks what changed against the database and the rules, writes it and stages the events.
func (s *Service) apply(ctx context.Context, tx db.Tx, actor reqctx.Actor, old Customer, in UpdateInput) (View, error) {
	if old.MergedInto != nil {
		return View{}, Merged()
	}
	c := old
	changed, err := s.merge(ctx, tx, &c, in)
	if err != nil {
		return View{}, err
	}
	if len(changed) == 0 {
		return s.view(ctx, tx, actor, old, nil)
	}
	if slices.Contains(changed, "arr_cents") || slices.Contains(changed, "currency") {
		if err = s.rebase(ctx, tx, &c); err != nil {
			return View{}, err
		}
	}
	out, err := s.store.Update(ctx, tx, c)
	if err != nil {
		return View{}, err
	}
	if err = emitAll(ctx, tx, updateEvents(old, out, changed)); err != nil {
		return View{}, err
	}
	return s.view(ctx, tx, actor, out, nil)
}
