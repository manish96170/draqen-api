//go:build dbtest

package scopes_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// In every workspace the customer "merged" was merged into "cust": the source and the target of the rewrite.
func (w *world) rewrite(t *testing.T, ws uuid.UUID, batch int) (res scopes.MergeResult, err error) {
	t.Helper()
	err = w.app(t, ws, func(ctx context.Context, q db.Querier) (e error) {
		res, e = scopes.RewriteCustomerBatch(ctx, q, ws, w.id(ws, "merged"), w.id(ws, "cust"), batch)
		return e
	})
	return res, err
}

func (w *world) scopeCount(t *testing.T, ws uuid.UUID, scope uuid.UUID) (n int) {
	t.Helper()
	err := w.app(t, ws, func(ctx context.Context, q db.Querier) error {
		return q.QueryRow(ctx, `SELECT count(*) FROM kb_audience_scopes WHERE scope_id = $1`, scope).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *world) moreCategories(t *testing.T, ws uuid.UUID, n int) []uuid.UUID {
	t.Helper()
	var ids []uuid.UUID
	for i := 0; i < n; i++ {
		id := uid(ws.String() + "/more/" + string(rune('a'+i)))
		w.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false);
INSERT INTO kb_categories (id, workspace_id, slug, language, name, sort_key, path) VALUES ('`+id.String()+`', '`+ws.String()+`', 'm`+string(rune('a'+i))+`', 'en', 'M', 'm', 'm`+string(rune('a'+i))+`')`)
		ids = append(ids, id)
	}
	return ids
}

func TestRewriteMovesDropsConflictsAndIsIdempotent(t *testing.T) {
	w := newWorld(t, "merge")
	ws := w.a
	src, tgt, tier := w.id(ws, "merged"), w.id(ws, "cust"), w.id(ws, "tier")
	art, cat := w.id(ws, "art"), w.id(ws, "cat")
	for _, r := range []struct {
		tt, st string
		target uuid.UUID
		scope  uuid.UUID
	}{{"article", "customer", art, src}, {"article", "customer", art, tgt}, {"category", "customer", cat, src}, {"category", "tier", cat, tier}} {
		if err := w.insert(t, ws, r.tt, r.target, r.st, r.scope); err != nil {
			t.Fatal(err)
		}
	}
	res, err := w.rewrite(t, ws, 0)
	if err != nil || res.Moved != 1 || res.Dropped != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if w.scopeCount(t, ws, src) != 0 || w.count(t, ws, art) != 1 || w.count(t, ws, cat) != 2 || w.scopeCount(t, ws, tier) != 1 {
		t.Fatal("the target wins on a conflict, the rest moves, tier scopes stay")
	}
	if n := w.scopeCount(t, ws, tgt); n != 2 {
		t.Fatalf("target rows %d", n)
	}
	again, err := w.rewrite(t, ws, 0)
	if err != nil || again != (scopes.MergeResult{}) {
		t.Fatalf("a second run does nothing: %+v %v", again, err)
	}
}

func TestRewriteInPagesAndOtherWorkspaceUntouched(t *testing.T) {
	w := newWorld(t, "merge-pages")
	ws := w.a
	src, tgt := w.id(ws, "merged"), w.id(ws, "cust")
	cats := w.moreCategories(t, ws, 7)
	for i, c := range cats {
		if err := w.insert(t, ws, "category", c, "customer", src); err != nil {
			t.Fatal(err)
		}
		if i%3 == 0 {
			if err := w.insert(t, ws, "category", c, "customer", tgt); err != nil {
				t.Fatal(err)
			}
		}
	}
	other := w.id(w.b, "merged")
	if err := w.insert(t, w.b, "category", w.id(w.b, "cat"), "customer", other); err != nil {
		t.Fatal(err)
	}
	res, err := w.rewrite(t, ws, 3)
	if err != nil || res.Moved != 4 || res.Dropped != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if w.scopeCount(t, ws, src) != 0 || w.scopeCount(t, ws, tgt) != 7 {
		t.Fatal("every category scoped to the target once")
	}
	if w.scopeCount(t, w.b, other) != 1 {
		t.Fatal("another workspace is untouched")
	}
	// the ids of another workspace named in this one's call match nothing
	err = w.app(t, ws, func(ctx context.Context, q db.Querier) error {
		r, e := scopes.RewriteCustomer(ctx, q, ws, other, w.id(w.b, "cust"))
		if r != (scopes.MergeResult{}) {
			t.Fatalf("%+v", r)
		}
		return e
	})
	if err != nil || w.scopeCount(t, w.b, other) != 1 {
		t.Fatalf("cross-tenant: %v", err)
	}
}

func TestRewriteStopsOnACancelledContextAndRerunFinishesTheJob(t *testing.T) {
	w := newWorld(t, "merge-cancel")
	ws := w.a
	src := w.id(ws, "merged")
	for _, c := range w.moreCategories(t, ws, 4) {
		if err := w.insert(t, ws, "category", c, "customer", src); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(bg)
	cancel()
	err := w.h.WithTx(bg, db.TxOptions{Workspace: ws}, func(_ context.Context, q db.Tx) error {
		_, e := scopes.RewriteCustomer(ctx, q, ws, src, w.id(ws, "cust"))
		return e
	})
	if !errors.Is(err, context.Canceled) || w.scopeCount(t, ws, src) != 4 {
		t.Fatalf("%v rows %d", err, w.scopeCount(t, ws, src))
	}
	if res, err := w.rewrite(t, ws, 2); err != nil || res.Moved != 4 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestRewriteRefusesNilIdsAndIgnoresSameCustomer(t *testing.T) {
	w := newWorld(t, "merge-args")
	err := w.app(t, w.a, func(ctx context.Context, q db.Querier) error {
		if _, e := scopes.RewriteCustomer(ctx, q, w.a, uuid.Nil, w.id(w.a, "cust")); e == nil {
			t.Fatal("nil source accepted")
		}
		r, e := scopes.RewriteCustomer(ctx, q, w.a, w.id(w.a, "cust"), w.id(w.a, "cust"))
		if r != (scopes.MergeResult{}) {
			t.Fatalf("%+v", r)
		}
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
}
