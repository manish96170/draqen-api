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
	versions, err := s.persist(ctx, tx, c, plan)
	if err != nil {
		return out, err
	}
	after, err := s.store.Ancestors(ctx, tx, c.WorkspaceID, c.ID)
	if err != nil {
		return out, err
	}
	evs, err := s.updates(ctx, tx, old, out, changed, desc, plan, versions, [2][]ChainNode{before, after})
	if err != nil {
		return out, err
	}
	// Events last: the unit audits and allocates the sync id at Emit, and the lock order of data-model 02 3.1 puts domain writes before it.
	return out, emitAll(ctx, tx, evs)
}

// persist rewrites the descendants and writes the redirects of the planned changes; it returns the new versions of the descendants.
func (s *Service) persist(ctx context.Context, tx db.Tx, c kb.Category, plan []Change) (map[uuid.UUID]int, error) {
	var versions map[uuid.UUID]int
	if len(plan) > 1 {
		var err error
		if versions, err = s.store.Rewrite(ctx, tx, c.WorkspaceID, plan[1:]); err != nil {
			return nil, err
		}
	}
	if len(plan) > 0 {
		paths, ids := RedirectRows(plan)
		return versions, s.store.Redirect(ctx, tx, c.WorkspaceID, c.Language, paths, ids, NewPaths(plan))
	}
	return versions, nil
}

// updates builds the kb_category.updated events of the category and of every descendant whose path or effective audience changed. The
// audience of each distinct state is read once (audCalc), however many descendants share it. The state of a descendant is the state of
// its parent chain plus itself, so one ancestor query serves the whole subtree.
func (s *Service) updates(ctx context.Context, tx db.Tx, old, c kb.Category, changed []string, desc []kb.Category, plan []Change,
	versions map[uuid.UUID]int, chains [2][]ChainNode) ([]pending, error) {
	all := [][]ChainNode{chains[0], chains[1]}
	calc, err := s.newCalc(ctx, tx, c.WorkspaceID, append(all, descNodes(desc))...)
	if err != nil {
		return nil, err
	}
	b, a := calc.state(chains[0]), calc.state(chains[1])
	root, err := calc.plan(ctx, tx, evUpdated, c, b, a, changed, fromOf(old, changed))
	if err != nil {
		return nil, err
	}
	evs := []pending{root}
	moved := map[uuid.UUID]Change{}
	for _, ch := range plan {
		moved[ch.ID] = ch
	}
	chainB, chainA := map[uuid.UUID][]ChainNode{c.ID: chains[0]}, map[uuid.UUID][]ChainNode{c.ID: chains[1]}
	for _, d := range desc {
		pb, pa := chainB[*d.ParentID], chainA[*d.ParentID]
		chainB[d.ID] = append(append([]ChainNode{}, pb...), ChainNode{d.ID, d.Audience})
		chainA[d.ID] = append(append([]ChainNode{}, pa...), ChainNode{d.ID, d.Audience})
		sb, sa := calc.state(chainB[d.ID]), calc.state(chainA[d.ID])
		ch, isMoved := moved[d.ID]
		if !isMoved && sb.key() == sa.key() {
			continue
		}
		if !isMoved {
			ch = Change{OldPath: d.Path, NewPath: d.Path, OldDepth: d.Depth, NewDepth: d.Depth}
		}
		fields := ChangedFields(ch)
		if sb.key() != sa.key() {
			fields = append(fields, "audience")
		}
		d.Path, d.Depth = ch.NewPath, ch.NewDepth
		d.Version = versions[d.ID]
		p, err := calc.plan(ctx, tx, evUpdated, d, sb, sa, fields, map[string]any{"path": ch.OldPath, "depth": ch.OldDepth})
		if err != nil {
			return nil, err
		}
		p.via = ":d"
		evs = append(evs, p)
	}
	return evs, nil
}

func descNodes(desc []kb.Category) []ChainNode {
	out := make([]ChainNode, len(desc))
	for i, d := range desc {
		out[i] = ChainNode{d.ID, d.Audience}
	}
	return out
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
