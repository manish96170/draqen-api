// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Delete is deleteKbCategory without move_articles_to (moving articles is KB-06): a category with a live child or a live article is refused
// with CategoryNotEmpty (RULE-15), an empty one is soft-deleted. The path is free again for a new category; no redirect is written.
func (s *Service) Delete(ctx context.Context, actor reqctx.Actor, in DeleteInput) error {
	return s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		c, err := s.lock(ctx, tx, ws, in.ID)
		if err != nil {
			return err
		}
		if err = checkVersion(c, in.ExpectedVersion); err != nil {
			return err
		}
		children, articles, err := s.store.Empty(ctx, tx, ws, c.ID)
		if err != nil {
			return err
		}
		if children || articles {
			return kb.CategoryNotEmpty()
		}
		chain, err := s.store.Ancestors(ctx, tx, ws, c.ID)
		if err != nil {
			return err
		}
		calc, err := s.newCalc(ctx, tx, ws, chain)
		if err != nil {
			return err
		}
		p, err := calc.plan(ctx, tx, evDeleted, c, calc.state(chain), audState{}, nil, nil)
		if err != nil {
			return err
		}
		now := clock.From(ctx).Now()
		if c.Version, err = s.store.SoftDelete(ctx, tx, ws, c.ID, now); err != nil {
			return err
		}
		c.DeletedAt = &now
		if err = s.store.DropTargetRedirects(ctx, tx, ws, c.ID); err != nil {
			return err
		}
		p.c = c
		return emitAll(ctx, tx, []pending{p})
	})
}
