//go:build dbtest

package category_test

import (
	"fmt"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb/category"
)

func TestRenameWith500ChildrenRewritesAndEmitsOncePerCategory(t *testing.T) {
	ws := wsID("scale")
	r := newRig(t, ws)
	p := r.create(t, ws, "Big", nil)
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%[1]s', false);
INSERT INTO kb_categories (id, workspace_id, parent_id, slug, language, name, audience, sort_key, path, depth)
SELECT gen_random_uuid(), '%[1]s', '%[2]s', 'k' || g, 'en', 'K' || g, 'public', lpad(g::text, 6, '0'), 'big/k' || g, 2 FROM generate_series(1, 500) g;`, ws, p.ID))
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: p.ID, ExpectedVersion: 1, Slug: ptr("large")}); err != nil {
		t.Fatal(err)
	}
	if got := r.events(t, ws, "kb_category.updated"); got != 501 {
		t.Fatalf("updated events = %d, want 501", got)
	}
	if got := r.count(t, ws, `SELECT count(*) FROM kb_categories WHERE workspace_id = $1 AND path LIKE 'large/k%'`, ws); got != 500 {
		t.Fatalf("rewritten children = %d", got)
	}
	if got := r.count(t, ws, `SELECT count(*) FROM kb_slug_redirects WHERE workspace_id = $1 AND old_path LIKE 'big%'`, ws); got != 501 {
		t.Fatalf("redirects = %d", got)
	}
}

func TestManyCollisionsAllSucceed(t *testing.T) {
	ws := wsID("120")
	r := newRig(t, ws)
	seen := map[string]bool{}
	for i := 0; i < 120; i++ {
		c := r.create(t, ws, "Same", nil)
		if seen[c.Path] {
			t.Fatalf("duplicate %q", c.Path)
		}
		seen[c.Path] = true
	}
	if !seen["same"] || !seen["same-2"] || !seen["same-120"] {
		t.Fatalf("suffixes -2..-120 expected: %v", len(seen))
	}
}
