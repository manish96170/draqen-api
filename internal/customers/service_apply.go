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
		return s.respond(ctx, tx, actor, old)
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
	v, err := s.respond(ctx, tx, actor, out) // every read before the first emit (lock order: audit.write is step 6)
	if err != nil {
		return View{}, err
	}
	if err = auditContract(ctx, tx, old, out, changed); err != nil {
		return View{}, err
	}
	return v, emitAll(ctx, tx, updateEvents(old, out, changed))
}
