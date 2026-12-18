//go:build dbtest

package category_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

func code(err error) string {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return ""
	}
	if c, ok := ae.Extensions["code"].(string); ok {
		return c
	}
	if len(ae.Fields) > 0 {
		return ae.Fields[0].Code
	}
	return string(ae.Code)
}

func TestCreateRootAndChildSetPathAndDepth(t *testing.T) {
	ws := wsID("create")
	r := newRig(t, ws)
	root := r.create(t, ws, "Getting Started", nil)
	child := r.create(t, ws, "Install", &root.ID)
	grand := r.create(t, ws, "Mac", &child.ID)
	for _, tc := range []struct {
		c     kb.Category
		path  string
		depth int
	}{{root, "getting-started", 1}, {child, "getting-started/install", 2}, {grand, "getting-started/install/mac", 3}} {
		if tc.c.Path != tc.path || tc.c.Depth != tc.depth || tc.c.Version != 1 || tc.c.Language != "en" || tc.c.Audience != kb.AudiencePublic {
			t.Errorf("%s: %+v", tc.path, tc.c)
		}
		if p, d := r.get(t, ws, tc.c.ID); p != tc.path || d != tc.depth {
			t.Errorf("stored %s %d", p, d)
		}
	}
	if n := r.events(t, ws, "kb_category.created"); n != 3 {
		t.Fatalf("created events = %d, want 3", n)
	}
	if _, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Too deep", ParentID: &grand.ID}); code(err) != kb.CodeCategoryDepth {
		t.Fatalf("depth 4: %v", err)
	}
}

func TestCreateReservedSlugAtDepthOne(t *testing.T) {
	ws := wsID("reserved")
	r := newRig(t, ws)
	if _, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "API"}); code(err) != kb.CodeSlugReserved {
		t.Fatalf("reserved root slug: %v", err)
	}
	root := r.create(t, ws, "Docs", nil)
	if c := r.create(t, ws, "API", &root.ID); c.Path != "docs/api" {
		t.Fatalf("reserved words are allowed deeper: %q", c.Path)
	}
}

func TestPathCollisionAppendsSuffix(t *testing.T) {
	ws := wsID("collide")
	r := newRig(t, ws)
	a, b, c := r.create(t, ws, "Guides", nil), r.create(t, ws, "Guides", nil), r.create(t, ws, "Guides", nil)
	if a.Path != "guides" || b.Path != "guides-2" || c.Path != "guides-3" || b.Slug != "guides-2" {
		t.Fatalf("paths %q %q %q slug %q", a.Path, b.Path, c.Path, b.Slug)
	}
	x := r.create(t, ws, "Setup", &a.ID)
	y := r.create(t, ws, "Setup", &a.ID)
	if x.Path != "guides/setup" || y.Path != "guides/setup-2" {
		t.Fatalf("child paths %q %q", x.Path, y.Path)
	}
}

func TestConcurrentCreatesNeverViolateTheIndex(t *testing.T) {
	ws := wsID("race")
	r := newRig(t, ws)
	const n = 6
	paths := make([]string, n)
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Race"})
			paths[i], errs[i] = c.Path, err
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range paths {
		if errs[i] != nil || seen[paths[i]] {
			t.Fatalf("writer %d: path %q err %v (seen %v)", i, paths[i], errs[i], seen)
		}
		seen[paths[i]] = true
	}
	if !seen["race"] || !seen["race-2"] || !seen["race-6"] {
		t.Fatalf("suffixes are not consecutive: %v", seen)
	}
	if got := r.count(t, ws, `SELECT count(DISTINCT path) FROM kb_categories WHERE workspace_id = $1`, ws); got != n {
		t.Fatalf("distinct live paths = %d", got)
	}
}

func TestCreateRLSIsolatesWorkspaces(t *testing.T) {
	a, b := wsID("rlsA"), wsID("rlsB")
	r := newRig(t, a, b)
	ca := r.create(t, a, "Shared", nil)
	cb := r.create(t, b, "Shared", nil)
	if ca.Path != "shared" || cb.Path != "shared" {
		t.Fatalf("the same path may live in two workspaces: %q %q", ca.Path, cb.Path)
	}
	if _, err := r.svc.Update(r.ctx, actor(b), category.UpdateInput{ID: ca.ID, ExpectedVersion: 1, Name: ptr("x")}); code(err) != "not_found" {
		t.Fatalf("workspace B reached a category of A: %v", err)
	}
	if got := r.count(t, b, `SELECT count(*) FROM kb_categories WHERE id = $1`, ca.ID); got != 0 {
		t.Fatalf("B sees %d rows of A", got)
	}
}

func ptr[T any](v T) *T { return &v }
