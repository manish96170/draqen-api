// kb:authoring

package category

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Move is moveKbCategory: reparent and/or reorder. A reparent rewrites path and depth of the category and all descendants and writes their
// redirects in the same transaction. CategoryCycle when the new parent is the category or below it; CategoryDepth when the category plus
// its own subtree would pass kb.MaxCategoryDepth.
func (s *Service) Move(ctx context.Context, actor reqctx.Actor, in MoveInput) (out kb.Category, err error) {
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) (err error) {
		out, err = s.move(ctx, tx, ws, in)
		return err
	})
	return out, err
}

func (s *Service) move(ctx context.Context, tx db.Tx, ws uuid.UUID, in MoveInput) (kb.Category, error) {
	var target *uuid.UUID
	if in.Parent.Set {
		target = in.Parent.Val
	}
	old, err := s.lock(ctx, tx, ws, in.ID, true, target)
	if err != nil {
		return old, err
	}
	if err = checkVersion(old, in.ExpectedVersion); err != nil {
		return old, err
	}
	c := old
	parentPath, parentDepth := ParentPath(old.Path), old.Depth-1
	if in.Parent.Set {
		if parentPath, parentDepth, err = s.target(ctx, tx, old, in.Parent.Val); err != nil {
			return old, err
		}
		c.ParentID = in.Parent.Val
	}
	sibs, err := s.store.Siblings(ctx, tx, ws, old.Language, c.ParentID, old.ID)
	if err != nil {
		return old, err
	}
	if c.SortKey, err = PlanSortKey(sibs, in.BeforeID, in.AfterID); err != nil {
		return old, err
	}
	if err = s.place(ctx, tx, &c, parentPath, parentDepth, old.Slug); err != nil {
		return old, err
	}
	return s.rewrite(ctx, tx, old, c, movedFields(old, c))
}

func movedFields(old, c kb.Category) []string {
	var out []string
	if old.ParentID != c.ParentID && (old.ParentID == nil || c.ParentID == nil || *old.ParentID != *c.ParentID) {
		out = append(out, "parent_id")
	}
	if old.Path != c.Path {
		out = append(out, "path")
	}
	if old.Depth != c.Depth {
		out = append(out, "depth")
	}
	return append(out, "sort_key")
}

// target loads and locks the new parent and returns its path and depth; a nil parent is the root.
func (s *Service) target(ctx context.Context, tx db.Tx, c kb.Category, parent *uuid.UUID) (string, int, error) {
	if parent == nil {
		return "", 0, nil
	}
	if *parent == c.ID {
		return "", 0, kb.CategoryCycle()
	}
	p, err := s.store.GetForUpdate(ctx, tx, c.WorkspaceID, *parent)
	if err != nil {
		return "", 0, err
	}
	if p.Language != c.Language {
		return "", 0, fieldErr("parent_id", "parent_language", "The parent uses another language.")
	}
	if strings.HasPrefix(p.Path+"/", c.Path+"/") {
		return "", 0, kb.CategoryCycle()
	}
	return p.Path, p.Depth, nil
}
