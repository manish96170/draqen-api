//go:build dbtest

package scopes_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// top is a third customer: merged (A) into cust (B) into top (C).
func (w *world) top(t *testing.T, ws uuid.UUID) uuid.UUID {
	t.Helper()
	id := w.id(ws, "top")
	w.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false);
INSERT INTO customers (id, workspace_id, name, slug) VALUES ('`+id.String()+`', '`+ws.String()+`', 'Top', 'top')`)
	return id
}

func (w *world) point(t *testing.T, ws, from uuid.UUID, to any) {
	t.Helper()
	w.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false);
UPDATE customers SET merged_into_customer_id = `+sqlID(to)+` WHERE id = '`+from.String()+`'`)
}

func sqlID(v any) string {
	if id, ok := v.(uuid.UUID); ok {
		return "'" + id.String() + "'"
	}
	return "NULL"
}

func (w *world) rewriteOf(t *testing.T, ws, src, tgt uuid.UUID) (res scopes.MergeResult) {
	t.Helper()
	err := w.app(t, ws, func(ctx context.Context, q db.Querier) (e error) {
		res, e = scopes.RewriteCustomer(ctx, q, ws, src, tgt)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (w *world) seedChain(t *testing.T, tag string) (ws, a, b, c uuid.UUID) {
	w2 := w
	ws = w2.a
	a, b, c = w.id(ws, "merged"), w.id(ws, "cust"), w.top(t, ws)
	cats := w.moreCategories(t, ws, 2)
	for _, cat := range cats {
		for _, s := range []uuid.UUID{a, b} {
			if err := w.insert(t, ws, "category", cat, "customer", s); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.insert(t, ws, "article", w.id(ws, "art"), "customer", a); err != nil {
		t.Fatal(err)
	}
	return ws, a, b, c
}

func (w *world) onlyOn(t *testing.T, ws, c uuid.UUID, n int) {
	t.Helper()
	if got := w.scopeCount(t, ws, c); got != n || w.scopeCount(t, ws, w.id(ws, "merged")) != 0 || w.scopeCount(t, ws, w.id(ws, "cust")) != 0 {
		t.Fatalf("rows on the live customer %d (want %d), on A %d, on B %d", got, n, w.scopeCount(t, ws, w.id(ws, "merged")), w.scopeCount(t, ws, w.id(ws, "cust")))
	}
}

func TestChainedMergeAThenBThenCEndsOnC(t *testing.T) {
	w := newWorld(t, "chain1")
	ws, a, b, c := w.seedChain(t, "1")
	w.rewriteOf(t, ws, a, b)
	w.point(t, ws, b, c)
	w.rewriteOf(t, ws, b, c)
	w.onlyOn(t, ws, c, 3)
}

func TestChainedMergeBToCFirstThenAToBEndsOnC(t *testing.T) {
	w := newWorld(t, "chain2")
	ws, a, b, c := w.seedChain(t, "2")
	w.point(t, ws, b, c)
	w.rewriteOf(t, ws, b, c)
	w.rewriteOf(t, ws, a, b)
	w.onlyOn(t, ws, c, 3)
}

func TestMergeEventForAChainEndsOnTheLiveCustomerAndCyclesMoveNothing(t *testing.T) {
	w := newWorld(t, "chain3")
	ws, a, b, c := w.seedChain(t, "3")
	w.point(t, ws, b, c)
	w.rewriteOf(t, ws, a, b)
	if w.scopeCount(t, ws, a) != 0 || w.scopeCount(t, ws, c) != 3 || w.scopeCount(t, ws, b) != 2 {
		t.Fatalf("A's rows go to C, B's own rows wait for their own event: a %d b %d c %d", w.scopeCount(t, ws, a), w.scopeCount(t, ws, b), w.scopeCount(t, ws, c))
	}
	w.point(t, ws, c, a)
	if err := w.insert(t, ws, "category", w.id(ws, "cat"), "customer", a); err != nil {
		t.Fatal(err)
	}
	if res := w.rewriteOf(t, ws, a, b); res != (scopes.MergeResult{}) || w.scopeCount(t, ws, a) != 1 {
		t.Fatalf("a cycle moves nothing: %+v", res)
	}
}

// A redelivered or stale customer.merged after the merge was undone moves nothing.
func TestStaleMergeEventAfterAnUndoMovesNothing(t *testing.T) {
	w := newWorld(t, "undo")
	ws := w.a
	a, b := w.id(ws, "merged"), w.id(ws, "cust")
	if err := w.insert(t, ws, "category", w.id(ws, "cat"), "customer", a); err != nil {
		t.Fatal(err)
	}
	w.point(t, ws, a, nil)
	if res := w.rewriteOf(t, ws, a, b); res != (scopes.MergeResult{}) || w.scopeCount(t, ws, a) != 1 {
		t.Fatalf("reverted merge: %+v", res)
	}
	w.point(t, ws, a, w.top(t, ws))
	if res := w.rewriteOf(t, ws, a, b); res != (scopes.MergeResult{}) || w.scopeCount(t, ws, a) != 1 {
		t.Fatalf("a target that is not on the chain: %+v", res)
	}
}

func TestDeletedDestinationReceivesNothingAndAnotherWorkspaceIsNotFollowed(t *testing.T) {
	w := newWorld(t, "chain-del")
	ws, a, b, c := w.seedChain(t, "4")
	w.point(t, ws, b, c)
	w.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false); UPDATE customers SET deleted_at = now() WHERE id = '`+c.String()+`'`)
	if res := w.rewriteOf(t, ws, a, b); res != (scopes.MergeResult{}) || w.scopeCount(t, ws, a) != 3 {
		t.Fatalf("deleted destination: %+v", res)
	}
	if res := w.rewriteOf(t, w.b, a, b); res != (scopes.MergeResult{}) || w.scopeCount(t, ws, a) != 3 {
		t.Fatalf("ids of another workspace: %+v", res)
	}
}
