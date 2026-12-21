// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Update is updateKbCategory: name, description, icon, audience and slug. A new slug is a rename: the path of the category and of every
// descendant is rewritten and redirects from the old paths are written in the same transaction (B78-KBPATH1). Audience scopes belong to KB-09.
func (s *Service) Update(ctx context.Context, actor reqctx.Actor, in UpdateInput) (out kb.Category, err error) {
	if err = ValidateUpdate(in); err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) (err error) {
		out, err = s.update(ctx, tx, ws, in)
		return err
	})
	return out, err
}

func (s *Service) update(ctx context.Context, tx db.Tx, ws uuid.UUID, in UpdateInput) (kb.Category, error) {
	guarded, err := s.audienceChanges(ctx, tx, ws, in)
	if err != nil {
		return kb.Category{}, err
	}
	old, err := s.lock(ctx, tx, ws, in.ID, guarded, nil)
	if err != nil {
		return old, err
	}
	if err = checkVersion(old, in.ExpectedVersion); err != nil {
		return old, err
	}
	c, changed := apply(old, in)
	if len(changed) == 0 {
		return old, nil
	}
	if err = s.checkNarrowing(ctx, tx, old, c.Audience); err != nil {
		return old, err
	}
	if c.Slug != old.Slug {
		parentPath, parentDepth := ParentPath(old.Path), old.Depth-1
		if err = s.place(ctx, tx, &c, parentPath, parentDepth, c.Slug); err != nil {
			return old, err
		}
		changed = append(changed, "path")
	}
	return s.rewrite(ctx, tx, old, c, changed)
}

// apply copies the patch onto old and names the changed columns.
func apply(old kb.Category, in UpdateInput) (kb.Category, []string) {
	c, changed := old, []string{}
	if in.Name != nil && *in.Name != old.Name {
		c.Name = *in.Name
		changed = append(changed, "name")
	}
	if in.Slug != nil && *in.Slug != old.Slug {
		c.Slug = *in.Slug
		changed = append(changed, "slug")
	}
	if in.Description.Set {
		c.Description = in.Description.Val
		changed = append(changed, "description")
	}
	if in.Icon.Set {
		c.Icon = in.Icon.Val
		changed = append(changed, "icon")
	}
	if in.Audience != nil && *in.Audience != old.Audience {
		c.Audience = *in.Audience
		changed = append(changed, "audience")
	}
	return c, changed
}

// checkNarrowing is RULE-4: a category may not become narrower than its published articles (public -> any article, customers -> customers
// or internal, internal -> internal). The category row is locked FOR UPDATE (s.lock: the whole chain and subtree root to leaf in one statement) before the published articles are counted.
//
// Lock order the article side must follow (hand-off for KB-06/07): the transaction that publishes an article, or changes its audience or
// category, takes SELECT ... FOR SHARE on the category chain rows root to leaf (ORDER BY depth, id) BEFORE it reads or updates the article row. The narrowing then waits for
// that transaction and counts its article after the commit; an article transaction that locked the article first could publish after the
// count. TestNarrowingSerialisesWithAPublishThatHoldsTheCategoryShareLock proves the narrowing side. A database trigger that enforces
// "published article audience <= category audience" would make it unconditional; adding it is an OWNER decision (suggested for KB-06).
func (s *Service) checkNarrowing(ctx context.Context, tx db.Tx, old kb.Category, next kb.Audience) error {
	var wider []string
	if next == old.Audience {
		return nil
	}
	switch next {
	case kb.AudiencePublic:
		return nil
	case kb.AudienceCustomers:
		wider = []string{string(kb.AudiencePublic)}
	default:
		wider = []string{string(kb.AudiencePublic), string(kb.AudienceCustomers)}
	}
	n, err := s.store.WiderArticles(ctx, tx, old.WorkspaceID, old.ID, wider)
	if err != nil {
		return err
	}
	if n > 0 {
		return AudienceNarrower(n)
	}
	return nil
}

// audienceChanges decides whether the update takes the workspace guard lock: only a supplied audience that differs from the one read without a lock.
// The read is not race-safe on its own: when a concurrent writer changes the audience after it, the guard trigger still try-locks the guard and
// answers 40001 (a whole-transaction retry) instead of letting two guarded writes overlap.
func (s *Service) audienceChanges(ctx context.Context, tx db.Tx, ws uuid.UUID, in UpdateInput) (bool, error) {
	if in.Audience == nil {
		return false, nil
	}
	cur, err := s.store.PeekAudience(ctx, tx, ws, in.ID)
	if err != nil {
		return false, err
	}
	return cur != *in.Audience, nil
}
