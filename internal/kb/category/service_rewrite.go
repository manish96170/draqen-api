// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// rewrite stores the changed category c (its path and depth already planned from old) and, when the path or depth changed, rewrites every
// descendant, writes the redirects of the category and of each descendant and emits kb_category.updated for all of them, in the caller's
// transaction (RULE-15, B78-KBPATH1). changed names the columns of c that differ from old.
func (s *Service) rewrite(ctx context.Context, tx db.Tx, old, c kb.Category, changed []string) (kb.Category, error) {
	desc, err := s.store.Descendants(ctx, tx, c.WorkspaceID, c.Language, old.Path)
	if err != nil {
		return c, err
	}
	nodes := make([]Node, len(desc))
	for i, d := range desc {
		nodes[i] = Node{ID: d.ID, Path: d.Path, Depth: d.Depth}
	}
	plan, err := PlanSubtree(Node{ID: old.ID, Path: old.Path, Depth: old.Depth}, c.Path, c.Depth, nodes)
	if err != nil {
		return c, err
	}
	out, err := s.store.Update(ctx, tx, c)
	if err != nil {
		return c, slugTaken(err, c.Slug)
	}
	var versions map[uuid.UUID]int
	if len(plan) > 1 {
		if versions, err = s.store.Rewrite(ctx, tx, c.WorkspaceID, plan[1:]); err != nil {
			return out, err
		}
	}
	if len(plan) > 0 {
		paths, ids := RedirectRows(plan)
		if err = s.store.Redirect(ctx, tx, c.WorkspaceID, c.Language, paths, ids, NewPaths(plan)); err != nil {
			return out, err
		}
	}
	// Events last: the unit audits and allocates the sync id at Emit, and the lock order of data-model 02 3.1 puts domain writes before it.
	if err = s.emit(ctx, tx, evUpdated, out, old.Audience, changed, fromOf(old, changed)); err != nil {
		return out, err
	}
	return out, s.emitDescendants(ctx, tx, desc, plan, versions)
}

func (s *Service) emitDescendants(ctx context.Context, tx db.Tx, desc []kb.Category, plan []Change, versions map[uuid.UUID]int) error {
	byID := make(map[uuid.UUID]kb.Category, len(desc))
	for _, d := range desc {
		byID[d.ID] = d
	}
	for _, ch := range plan {
		d, ok := byID[ch.ID]
		if !ok {
			continue
		}
		d.Path, d.Depth, d.Version = ch.NewPath, ch.NewDepth, versions[ch.ID]
		if err := s.emit(ctx, tx, evUpdated, d, d.Audience, ChangedFields(ch), map[string]any{"path": ch.OldPath, "depth": ch.OldDepth}); err != nil {
			return err
		}
	}
	return nil
}

func fromOf(old kb.Category, changed []string) map[string]any {
	out := map[string]any{}
	for _, f := range changed {
		switch f {
		case "name":
			out[f] = old.Name
		case "slug":
			out[f] = old.Slug
		case "path":
			out[f] = old.Path
		case "depth":
			out[f] = old.Depth
		case "audience":
			out[f] = string(old.Audience)
		case "parent_id":
			out[f] = old.ParentID
		case "sort_key":
			out[f] = old.SortKey
		}
	}
	return out
}
