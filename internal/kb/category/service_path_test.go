package category_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func nid(n byte) uuid.UUID { return uuid.UUID{15: n} }

func TestPathHelpers(t *testing.T) {
	for _, tc := range []struct{ path, parent, last string }{{"a", "", "a"}, {"a/b", "a", "b"}, {"a/b/c", "a/b", "c"}} {
		if category.ParentPath(tc.path) != tc.parent || category.LastSegment(tc.path) != tc.last || category.JoinPath(tc.parent, tc.last) != tc.path {
			t.Errorf("%s: parent %q last %q", tc.path, category.ParentPath(tc.path), category.LastSegment(tc.path))
		}
	}
}

func TestPlanSubtree(t *testing.T) {
	root := category.Node{ID: nid(1), Path: "guides", Depth: 1}
	kids := []category.Node{{ID: nid(2), Path: "guides/setup", Depth: 2}, {ID: nid(3), Path: "guides/setup/mac", Depth: 3}}
	for _, tc := range []struct {
		name     string
		root     category.Node
		path     string
		depth    int
		desc     []category.Node
		want     []category.Change
		wantCode string
	}{
		{name: "rename root rewrites every descendant", root: root, path: "docs", depth: 1, desc: kids, want: []category.Change{
			{ID: nid(1), OldPath: "guides", NewPath: "docs", OldDepth: 1, NewDepth: 1},
			{ID: nid(2), OldPath: "guides/setup", NewPath: "docs/setup", OldDepth: 2, NewDepth: 2},
			{ID: nid(3), OldPath: "guides/setup/mac", NewPath: "docs/setup/mac", OldDepth: 3, NewDepth: 3}}},
		{name: "unchanged path gives no change", root: root, path: "guides", depth: 1, desc: kids},
		{name: "move a leaf deeper", root: kids[1], path: "docs/mac", depth: 2, want: []category.Change{
			{ID: nid(3), OldPath: "guides/setup/mac", NewPath: "docs/mac", OldDepth: 3, NewDepth: 2}}},
		{name: "move a root under a root shifts the subtree", root: root, path: "docs/guides", depth: 2, desc: kids[:1], want: []category.Change{
			{ID: nid(1), OldPath: "guides", NewPath: "docs/guides", OldDepth: 1, NewDepth: 2},
			{ID: nid(2), OldPath: "guides/setup", NewPath: "docs/guides/setup", OldDepth: 2, NewDepth: 3}}},
		{name: "subtree depth overflow", root: root, path: "docs/guides", depth: 2, desc: kids, wantCode: kb.CodeCategoryDepth},
		{name: "own depth overflow", root: kids[0], path: "a/b/c/d", depth: 4, wantCode: kb.CodeCategoryDepth},
	} {
		got, err := category.PlanSubtree(tc.root, tc.path, tc.depth, tc.desc)
		if tc.wantCode != "" {
			var ae *apperr.Error
			if !errors.As(err, &ae) || len(ae.Fields) != 1 || ae.Fields[0].Code != tc.wantCode {
				t.Errorf("%s: err = %v", tc.name, err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v err %v", tc.name, got, err)
		}
	}
}

func TestPlanSubtreeRejectsForeignDescendant(t *testing.T) {
	_, err := category.PlanSubtree(category.Node{ID: nid(1), Path: "a", Depth: 1}, "b", 1, []category.Node{{ID: nid(2), Path: "x/y", Depth: 2}})
	if err == nil {
		t.Fatal("a row outside the subtree was accepted")
	}
}

func TestRedirectRowsNeverPointAtThemselves(t *testing.T) {
	paths, ids := category.RedirectRows([]category.Change{
		{ID: nid(1), OldPath: "a", NewPath: "b"}, {ID: nid(2), OldPath: "a/x", NewPath: "b/x"}, {ID: nid(3), OldPath: "same", NewPath: "same", OldDepth: 1, NewDepth: 2}, {ID: nid(4), NewPath: "new"},
	})
	if !reflect.DeepEqual(paths, []string{"a", "a/x"}) || !reflect.DeepEqual(ids, []uuid.UUID{nid(1), nid(2)}) {
		t.Fatalf("paths %v ids %v", paths, ids)
	}
	if got := category.NewPaths([]category.Change{{NewPath: "b"}, {NewPath: "b/x"}}); !reflect.DeepEqual(got, []string{"b", "b/x"}) {
		t.Fatalf("new paths %v", got)
	}
}

func TestPathSuffixPlanning(t *testing.T) {
	taken := map[string]bool{"guides": true, "guides-2": true, "guides/setup": true}
	free := func(p string) bool { return taken[p] }
	for _, tc := range []struct{ in, want string }{{"guides", "guides-3"}, {"guides/setup", "guides/setup-2"}, {"faq", "faq"}} {
		got, ok := kb.NextFreePath(tc.in, free, 0)
		if !ok || got != tc.want {
			t.Errorf("%s: got %q ok %v want %q", tc.in, got, ok, tc.want)
		}
	}
	if got := category.ChangedFields(category.Change{OldPath: "a", NewPath: "b", OldDepth: 1, NewDepth: 2}); !reflect.DeepEqual(got, []string{"path", "depth"}) {
		t.Fatalf("changed %v", got)
	}
}
