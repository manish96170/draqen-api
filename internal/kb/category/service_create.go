// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Create is createKbCategory: a root or a child (depth 1..3), slug from the name unless given, path suffixed on a collision (RULE-14,
// RULE-15, B78-KBPATH1). A unique violation of the path index (a writer that bypassed the lock) is retried MaxPathRetries times, then SlugTaken.
func (s *Service) Create(ctx context.Context, actor reqctx.Actor, in CreateInput) (out kb.Category, err error) {
	in, err = ValidateCreate(in)
	if err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) (err error) {
		out, err = s.create(ctx, tx, ws, in)
		return err
	})
	return out, err
}

func (s *Service) create(ctx context.Context, tx db.Tx, ws uuid.UUID, in CreateInput) (kb.Category, error) {
	c := kb.Category{ID: s.newID(), WorkspaceID: ws, ParentID: in.ParentID, TranslationGroupID: in.TranslationGroupID, Name: in.Name,
		Description: in.Description, Icon: in.Icon, Audience: in.Audience, Language: in.Language}
	var parentPath string
	var parentDepth int
	if in.ParentID != nil {
		if err := kb.LockGuard(ctx, tx, ws); err != nil {
			return c, err
		}
		lang, err := s.store.Peek(ctx, tx, ws, *in.ParentID)
		if err != nil {
			return c, err
		}
		if c.Language != "" && c.Language != lang {
			return c, fieldErr("language", "parent_language", "A child uses the language of its parent.")
		}
		c.Language = lang
	} else if c.Language == "" {
		lang, err := s.store.DefaultLanguage(ctx, tx, ws)
		if err != nil {
			return c, err
		}
		c.Language = lang
	}
	if err := s.store.LockPaths(ctx, tx, ws, c.Language); err != nil {
		return c, err
	}
	if n, err := s.store.CountLive(ctx, tx, ws, c.Language); err != nil {
		return c, err
	} else if n >= MaxCategoriesPerLanguage {
		return c, CategoryLimit()
	}
	if in.ParentID != nil {
		if err := s.store.LockSet(ctx, tx, ws, uuid.Nil, *in.ParentID); err != nil {
			return c, err
		}
		p, err := s.store.GetForUpdate(ctx, tx, ws, *in.ParentID)
		if err != nil {
			return c, err
		}
		parentPath, parentDepth = p.Path, p.Depth
	}
	key, err := s.lastKey(ctx, tx, c)
	if err != nil {
		return c, err
	}
	c.SortKey = key
	return s.insertFree(ctx, tx, c, parentPath, parentDepth, in.Slug)
}

func (s *Service) lastKey(ctx context.Context, tx db.Tx, c kb.Category) (string, error) {
	sibs, err := s.store.Siblings(ctx, tx, c.WorkspaceID, c.Language, c.ParentID, c.ID)
	if err != nil {
		return "", err
	}
	return PlanSortKey(sibs, nil, nil)
}

// insertFree plans the free path and inserts; the retry covers a row that became visible between the plan and the insert.
func (s *Service) insertFree(ctx context.Context, tx db.Tx, c kb.Category, parentPath string, parentDepth int, slug string) (kb.Category, error) {
	for try := 0; try <= MaxPathRetries; try++ {
		if err := s.place(ctx, tx, &c, parentPath, parentDepth, slug); err != nil {
			return c, err
		}
		out, inserted, err := s.store.Insert(ctx, tx, c)
		if err != nil {
			return c, slugTaken(err, slug)
		}
		if inserted {
			if err = s.store.DropRedirects(ctx, tx, out.WorkspaceID, out.Language, []string{out.Path}); err != nil {
				return out, err
			}
			return out, s.emitCreated(ctx, tx, out)
		}
	}
	return c, kb.SlugTaken(slug)
}

func (s *Service) emitCreated(ctx context.Context, tx db.Tx, c kb.Category) error {
	chain, err := s.store.Ancestors(ctx, tx, c.WorkspaceID, c.ID)
	if err != nil {
		return err
	}
	return emitAll(ctx, tx, []pending{{typ: evCreated, c: c, after: effective(chain)}})
}
