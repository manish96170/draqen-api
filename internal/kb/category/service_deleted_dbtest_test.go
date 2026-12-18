//go:build dbtest

package category_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Deleted leaves are never loaded: only the live descendants and their ancestors (deleted or archived ones included, they hide the live
// rows below them) are. 2,000 deleted leaves must not change what an update of the parent reads.
func TestRenameIgnoresDeletedLeavesButKeepsHiddenAncestors(t *testing.T) {
	ws := wsID("deleted-leaves")
	r := newRig(t, ws)
	root := r.create(t, ws, "Root", nil)
	mid := r.create(t, ws, "Mid", &root.ID)
	gc := r.create(t, ws, "Leaf", &mid.ID)
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%[1]s', false);
UPDATE kb_categories SET deleted_at = now() WHERE id = '%[3]s';
INSERT INTO kb_categories (id, workspace_id, parent_id, slug, language, name, audience, sort_key, path, depth, deleted_at)
SELECT gen_random_uuid(), '%[1]s', '%[2]s', 'd' || g, 'en', 'D' || g, 'public', lpad(g::text, 6, '0'), 'root/d' || g, 2, now() FROM generate_series(1, 2000) g;`, ws, root.ID, mid.ID))
	var loaded int
	ctx := reqctx.WithActor(r.ctx, actor(ws))
	err := r.h.Read(ctx, func(ctx context.Context, q db.Querier) error {
		nodes, err := category.PgStore{}.SubtreeNodes(ctx, q, ws, root.ID, []uuid.UUID{gc.ID})
		loaded = len(nodes)
		return err
	})
	if err != nil || loaded != 2 {
		t.Fatalf("loaded %d rows (err %v), want the deleted middle category and the live leaf only", loaded, err)
	}
	if _, err = r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: root.ID, ExpectedVersion: 1, Slug: ptr("renamed")}); err != nil {
		t.Fatal(err)
	}
	for _, e := range r.envelopes(t, ws, "kb_category.updated") {
		if e.Payload.Category.ID == gc.ID.String() && (e.Payload.Effective != "internal" || e.Payload.After) {
			t.Fatalf("a live category below a deleted one stays hidden from customers: %+v", e)
		}
	}
}
