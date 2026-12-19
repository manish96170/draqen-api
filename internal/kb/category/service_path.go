// kb:authoring

package category

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
)

// ParentPath is the path without its last segment ("" for a root).
func ParentPath(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

// LastSegment is the slug a path ends in.
func LastSegment(p string) string { return p[strings.LastIndexByte(p, '/')+1:] }

// JoinPath is the path of a category with slug under the parent path ("" for a root).
func JoinPath(parent, slug string) string {
	if parent == "" {
		return slug
	}
	return parent + "/" + slug
}

// PlanSubtree is the path and depth rewrite of a renamed or moved category (RULE-15): root gets newPath and newDepth, every descendant keeps
// its path below the root and its distance from the root. Only the rows whose path or depth changes are returned, root first, then the
// descendants as given. CategoryDepth when the root or any descendant would be deeper than kb.MaxCategoryDepth, so the depth of the
// subtree is counted, not only the depth of the new parent.
func PlanSubtree(root Node, newPath string, newDepth int, desc []Node) ([]Change, error) {
	if newDepth < 1 {
		return nil, fmt.Errorf("category: depth %d below 1", newDepth)
	}
	delta := newDepth - root.Depth
	var out []Change
	add := func(n Node, path string, depth int) {
		if path != n.Path || depth != n.Depth {
			out = append(out, Change{ID: n.ID, OldPath: n.Path, NewPath: path, OldDepth: n.Depth, NewDepth: depth})
		}
	}
	if newDepth > kb.MaxCategoryDepth {
		return nil, kb.CategoryDepth()
	}
	add(root, newPath, newDepth)
	for _, d := range desc {
		rest, ok := strings.CutPrefix(d.Path, root.Path+"/")
		if !ok {
			return nil, fmt.Errorf("category: path %q is not below %q", d.Path, root.Path)
		}
		if d.Depth+delta > kb.MaxCategoryDepth {
			return nil, kb.CategoryDepth()
		}
		add(d, newPath+"/"+rest, d.Depth+delta)
	}
	return out, nil
}

// RedirectRows lists the old paths and target ids of the redirects a rewrite writes: one per changed row, never a path to itself.
func RedirectRows(changes []Change) (paths []string, ids []uuid.UUID) {
	for _, c := range changes {
		if c.OldPath != "" && c.OldPath != c.NewPath {
			paths, ids = append(paths, c.OldPath), append(ids, c.ID)
		}
	}
	return paths, ids
}

// NewPaths lists the paths the rewrite makes live; redirects that start at them are dropped.
func NewPaths(changes []Change) []string {
	out := make([]string, 0, len(changes))
	for _, c := range changes {
		out = append(out, c.NewPath)
	}
	return out
}

// ChangedFields names the columns a rewrite changed on one row, for the event payload.
func ChangedFields(c Change) []string {
	var out []string
	if c.OldPath != c.NewPath {
		out = append(out, "path")
	}
	if c.OldDepth != c.NewDepth {
		out = append(out, "depth")
	}
	return out
}
