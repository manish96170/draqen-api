//go:build dbtest

package category_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

type tree struct{ root, child, grand kb.Category }

func seedTree(t *testing.T, r *rig, ws uuid.UUID, root string) tree {
	t.Helper()
	a := r.create(t, ws, root, nil)
	b := r.create(t, ws, "Setup", &a.ID)
	c := r.create(t, ws, "Mac", &b.ID)
	return tree{a, b, c}
}

func TestRenameRootRewritesDescendantsAndWritesRedirects(t *testing.T) {
	ws := wsID("rename")
	r := newRig(t, ws)
	tr := seedTree(t, r, ws, "Guides")
	out, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: tr.root.ID, ExpectedVersion: 1, Slug: ptr("docs")})
	if err != nil || out.Path != "docs" || out.Version != 2 {
		t.Fatalf("rename: %+v %v", out, err)
	}
	for id, want := range map[uuid.UUID]string{tr.child.ID: "docs/setup", tr.grand.ID: "docs/setup/mac"} {
		if p, d := r.get(t, ws, id); p != want || d != len(want)-len(replaceSlash(want))+1 {
			t.Errorf("descendant %q depth %d", p, d)
		}
	}
	for old, id := range map[string]uuid.UUID{"guides": tr.root.ID, "guides/setup": tr.child.ID, "guides/setup/mac": tr.grand.ID} {
		if got := r.redirect(t, ws, old); got != id {
			t.Errorf("redirect %s -> %s, want %s", old, got, id)
		}
	}
	if n := r.events(t, ws, "kb_category.updated"); n != 3 {
		t.Fatalf("updated events = %d, want 3 (category and two descendants)", n)
	}
	if _, err = r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: tr.root.ID, ExpectedVersion: 1, Name: ptr("x")}); code(err) != "conflict" {
		t.Fatalf("stale version: %v", err)
	}
}

func replaceSlash(s string) string {
	out := ""
	for _, r := range s {
		if r != '/' {
			out += string(r)
		}
	}
	return out
}

func TestRenameIntoTakenPathGetsSuffixAndNoSelfRedirect(t *testing.T) {
	ws := wsID("rename-taken")
	r := newRig(t, ws)
	a, b := r.create(t, ws, "Alpha", nil), r.create(t, ws, "Beta", nil)
	out, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: b.ID, ExpectedVersion: 1, Slug: ptr("alpha")})
	if err != nil || out.Path != "alpha-2" || out.Slug != "alpha-2" {
		t.Fatalf("rename onto a taken path: %+v %v", out, err)
	}
	same, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: a.ID, ExpectedVersion: 1, Slug: ptr("alpha")})
	if err != nil || same.Version != 1 {
		t.Fatalf("a no-op rename must not write: %+v %v", same, err)
	}
	if r.redirect(t, ws, "alpha") != uuid.Nil {
		t.Fatal("redirect from a live path")
	}
	if r.redirect(t, ws, "beta") != b.ID {
		t.Fatal("old path of the renamed category has no redirect")
	}
}

func TestRenameBackDropsRedirectOfTheLivePath(t *testing.T) {
	ws := wsID("rename-back")
	r := newRig(t, ws)
	a := r.create(t, ws, "Alpha", nil)
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: a.ID, ExpectedVersion: 1, Slug: ptr("omega")}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: a.ID, ExpectedVersion: 2, Slug: ptr("alpha")}); err != nil {
		t.Fatal(err)
	}
	if r.redirect(t, ws, "alpha") != uuid.Nil || r.redirect(t, ws, "omega") != a.ID {
		t.Fatal("redirects after rename back")
	}
}

func TestMoveUnderOtherParentRewritesSubtree(t *testing.T) {
	ws := wsID("move")
	r := newRig(t, ws)
	tr := seedTree(t, r, ws, "Guides")
	other := r.create(t, ws, "Archive", nil)
	out, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: tr.child.ID, Parent: category.Some(&other.ID)})
	if err != nil || out.Path != "archive/setup" || out.Depth != 2 || out.ParentID == nil || *out.ParentID != other.ID {
		t.Fatalf("move: %+v %v", out, err)
	}
	if p, d := r.get(t, ws, tr.grand.ID); p != "archive/setup/mac" || d != 3 {
		t.Fatalf("grandchild %q %d", p, d)
	}
	if r.redirect(t, ws, "guides/setup") != tr.child.ID || r.redirect(t, ws, "guides/setup/mac") != tr.grand.ID {
		t.Fatal("redirects of the moved subtree")
	}
	top, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: tr.child.ID, Parent: category.Some[*uuid.UUID](nil)})
	if err != nil || top.Path != "setup" || top.Depth != 1 {
		t.Fatalf("move to root: %+v %v", top, err)
	}
	if p, d := r.get(t, ws, tr.grand.ID); p != "setup/mac" || d != 2 {
		t.Fatalf("grandchild after move to root %q %d", p, d)
	}
}

func TestMoveRefusesCycleAndDepthOverflow(t *testing.T) {
	ws := wsID("move-bad")
	r := newRig(t, ws)
	tr := seedTree(t, r, ws, "Guides")
	other := r.create(t, ws, "Other", nil)
	otherKid := r.create(t, ws, "Kid", &other.ID)
	for name, parent := range map[string]uuid.UUID{"self": tr.root.ID, "child": tr.child.ID, "grandchild": tr.grand.ID} {
		if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: tr.root.ID, Parent: category.Some(&parent)}); code(err) != kb.CodeCategoryCycle {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: tr.root.ID, Parent: category.Some(&otherKid.ID)}); code(err) != kb.CodeCategoryDepth {
		t.Fatalf("a 3 level subtree under a depth 2 parent: %v", err)
	}
	if _, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: tr.child.ID, Parent: category.Some(&otherKid.ID)}); code(err) != kb.CodeCategoryDepth {
		t.Fatalf("a depth 2 subtree under depth 2: %v", err)
	}
	if p, _ := r.get(t, ws, tr.root.ID); p != "guides" {
		t.Fatalf("a refused move changed the path: %q", p)
	}
}

func TestMoveReordersAmongSiblings(t *testing.T) {
	ws := wsID("reorder")
	r := newRig(t, ws)
	a, b, c := r.create(t, ws, "Aa", nil), r.create(t, ws, "Bb", nil), r.create(t, ws, "Cc", nil)
	out, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: c.ID, BeforeID: &a.ID})
	if err != nil || !(out.SortKey < a.SortKey) || out.Path != "cc" || out.Version != 2 {
		t.Fatalf("reorder: %+v %v", out, err)
	}
	if r.redirect(t, ws, "cc") != uuid.Nil {
		t.Fatal("a reorder writes no redirect")
	}
	_ = b
}
