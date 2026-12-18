//go:build dbtest

package category_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (r *rig) seedCategories(t *testing.T, ws uuid.UUID, language string, n int) {
	t.Helper()
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%[1]s', false);
INSERT INTO kb_categories (id, workspace_id, slug, language, name, audience, sort_key, path, depth)
SELECT gen_random_uuid(), '%[1]s', 's' || g, '%[2]s', 'S' || g, 'public', lpad(g::text, 6, '0'), 's' || g, 1 FROM generate_series(1, %[3]d) g;`, ws, language, n))
}

func TestCategoryLimitIsEnforcedAtTheBoundary(t *testing.T) {
	ws := wsID("limit")
	r := newRig(t, ws)
	r.seedCategories(t, ws, "en", category.MaxCategoriesPerLanguage-1)
	if _, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Number 500"}); err != nil {
		t.Fatalf("the 500th category: %v", err)
	}
	if _, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Number 501"}); code(err) != category.CodeCategoryLimit {
		t.Fatalf("the 501st category: %v", err)
	}
	if _, err := r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: "Other language", Language: "de"}); err != nil {
		t.Fatalf("the limit is per language: %v", err)
	}
	rows, err := r.svc.List(reqctx.WithActor(r.ctx, actor(ws)), actor(ws), category.ListQuery{Language: "en"})
	if err != nil || len(rows) != category.MaxCategoriesPerLanguage {
		t.Fatalf("the tree returns every row of a full language: %d %v", len(rows), err)
	}
}

func TestConcurrentCreatesRaceForTheLastSlots(t *testing.T) {
	ws := wsID("limit-race")
	r := newRig(t, ws)
	r.seedCategories(t, ws, "en", category.MaxCategoriesPerLanguage-3)
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.svc.Create(r.ctx, actor(ws), category.CreateInput{Name: fmt.Sprintf("Racer %d", i)})
		}()
	}
	wg.Wait()
	ok := 0
	for _, e := range errs {
		switch {
		case e == nil:
			ok++
		case code(e) != category.CodeCategoryLimit:
			t.Fatalf("unexpected error: %v", e)
		}
	}
	if ok != 3 {
		t.Fatalf("%d creates succeeded, want exactly 3", ok)
	}
	if got := r.count(t, ws, `SELECT count(*) FROM kb_categories WHERE workspace_id = $1 AND language = 'en' AND deleted_at IS NULL`, ws); got != category.MaxCategoriesPerLanguage {
		t.Fatalf("live categories = %d", got)
	}
}

func TestLiveGrandchildOfADeletedParentIsInternal(t *testing.T) {
	ws := wsID("deleted-mid")
	r := newRig(t, ws)
	root := r.create(t, ws, "Root", nil)
	mid := r.create(t, ws, "Mid", &root.ID)
	gc := r.create(t, ws, "Leaf", &mid.ID)
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+ws.String()+"', false); UPDATE kb_categories SET deleted_at = now() WHERE id = '"+mid.ID.String()+"';")
	if _, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: root.ID, ExpectedVersion: 1, Slug: ptr("renamed")}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range r.envelopes(t, ws, "kb_category.updated") {
		if e.Payload.Category.ID == gc.ID.String() {
			found = true
			if e.Payload.Effective != "internal" || e.Payload.After || e.Payload.Before || e.Visibility != "internal" {
				t.Fatalf("a live category below a deleted one is hidden from customers: %+v", e)
			}
		}
	}
	if !found {
		t.Fatal("the moved grandchild has no event")
	}
}
