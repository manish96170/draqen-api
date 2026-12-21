// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// rewrite stores the changed category c (its path and depth already planned from old) and, when the path or depth changed, rewrites every
// descendant, writes the redirects of the category and of each descendant and emits kb_category.updated for every category whose path or
// effective audience changed, in the caller's transaction (RULE-15, B78-KBPATH1). changed names the columns of c that differ from old.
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
	before, err := s.store.Ancestors(ctx, tx, c.WorkspaceID, old.ID)
	if err != nil {
		return c, err
	}
	out, err := s.store.Update(ctx, tx, c)
	if err != nil {
		return c, slugTaken(err, c.Slug)
	}
	after, err := s.store.Ancestors(ctx, tx, c.WorkspaceID, c.ID)
	if err != nil {
		return out, err
	}
	live := make([]uuid.UUID, len(desc))
	for i, d := range desc {
		live[i] = d.ID
	}
	sub, err := s.store.SubtreeNodes(ctx, tx, c.WorkspaceID, c.ID, live)
	if err != nil {
		return out, err
	}
	evs, hit := affected(old, out, changed, desc, plan, sub, [2][]ChainNode{before, after})
	versions, err := s.persist(ctx, tx, c, plan, hit)
	if err != nil {
		return out, err
	}
	for i := 1; i < len(evs); i++ {
		evs[i].c.Version = versions[evs[i].c.ID]
	}
	// Events last: the unit audits and allocates the sync id at Emit, and the lock order of data-model 02 3.1 puts domain writes before it.
	return out, emitAll(ctx, tx, evs)
}

// persist rewrites the path, depth and version of the descendants that moved or whose effective audience changed (the version bump keeps
// their event idempotency keys distinct per transition) and writes the redirects of the moved ones.
func (s *Service) persist(ctx context.Context, tx db.Tx, c kb.Category, plan, hit []Change) (map[uuid.UUID]int, error) {
	var versions map[uuid.UUID]int
	if len(hit) > 0 {
		var err error
		if versions, err = s.store.Rewrite(ctx, tx, c.WorkspaceID, hit); err != nil {
			return nil, err
		}
	}
	if len(plan) > 0 {
		paths, ids := RedirectRows(plan)
		return versions, s.store.Redirect(ctx, tx, c.WorkspaceID, c.Language, paths, ids, NewPaths(plan))
	}
	return versions, nil
}

// affected builds the events of the category and of every descendant whose path or effective audience changed, and the rewrite list of
// those descendants. The chain of a descendant is built from the live descendants and their ancestors (deleted and archived ones included), so a hidden node
// anywhere on it makes the descendant internal, as the visibility predicate reads it.
func affected(old, c kb.Category, changed []string, desc []kb.Category, plan []Change, nodes []SubNode, chains [2][]ChainNode) ([]pending, []Change) {
	b, a := effective(chains[0]), effective(chains[1])
	evs := []pending{{typ: evUpdated, c: c, before: b, after: a, changed: changed, from: fromOf(old, changed)}}
	moved := map[uuid.UUID]Change{}
	for _, ch := range plan {
		moved[ch.ID] = ch
	}
	cb, ca := map[uuid.UUID][]ChainNode{c.ID: chains[0]}, map[uuid.UUID][]ChainNode{c.ID: chains[1]}
	for _, n := range nodes {
		cb[n.ID], ca[n.ID] = extend(cb[n.Parent], n.ChainNode), extend(ca[n.Parent], n.ChainNode)
	}
	var hit []Change
	for _, d := range desc {
		sb, sa := effective(cb[d.ID]), effective(ca[d.ID])
		ch, isMoved := moved[d.ID]
		if !isMoved && sb == sa {
			continue
		}
		if !isMoved {
			ch = Change{ID: d.ID, OldPath: d.Path, NewPath: d.Path, OldDepth: d.Depth, NewDepth: d.Depth}
		}
		fields := ChangedFields(ch)
		if sb != sa {
			fields = append(fields, "audience")
		}
		d.Path, d.Depth = ch.NewPath, ch.NewDepth
		evs = append(evs, pending{typ: evUpdated, c: d, before: sb, after: sa, changed: fields, from: map[string]any{"path": ch.OldPath, "depth": ch.OldDepth}})
		hit = append(hit, ch)
	}
	return evs, hit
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
