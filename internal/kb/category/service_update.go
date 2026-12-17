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
	old, err := s.lock(ctx, tx, ws, in.ID)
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
