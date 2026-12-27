//go:build dbtest

package scopes_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (w *world) holder(t *testing.T, ws uuid.UUID, sql string) *pgx.Conn {
	t.Helper()
	cn := w.tdb.OwnerConn(t)
	for _, q := range []string{`SELECT set_config('app.workspace_id', '` + ws.String() + `', false)`, `BEGIN`, sql} {
		if _, err := cn.Exec(bg, q); err != nil {
			t.Fatal(err)
		}
	}
	return cn
}

func (w *world) rewriteAsync(ws, src, tgt uuid.UUID, page int) chan error {
	done := make(chan error, 1)
	go func() {
		done <- w.h.WithTx(bg, db.TxOptions{Workspace: ws}, func(ctx context.Context, q db.Tx) error {
			_, err := scopes.RewriteCustomerBatch(ctx, q, ws, src, tgt, page)
			return err
		})
	}()
	return done
}

// A writer that deletes the target row (SetScopes removing the target customer) and has not committed: the rewrite waits on that row, and when it
// is gone the source row must MOVE, not be dropped as a duplicate of a row that no longer exists. Fails when the target rows are not locked.
func TestRewriteWaitsForTheTargetRowAndDoesNotDropTheSourceRow(t *testing.T) {
	w := newWorld(t, "lock-target")
	ws := w.a
	src, tgt, cat := w.id(ws, "merged"), w.id(ws, "cust"), w.id(ws, "cat")
	for _, s := range []uuid.UUID{src, tgt} {
		if err := w.insert(t, ws, "category", cat, "customer", s); err != nil {
			t.Fatal(err)
		}
	}
	h := w.holder(t, ws, `DELETE FROM kb_audience_scopes WHERE target_id = '`+cat.String()+`' AND scope_id = '`+tgt.String()+`'`)
	done := w.rewriteAsync(ws, src, tgt, 0)
	waitForLockWait(t, w)
	if _, err := h.Exec(bg, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if w.scopeCount(t, ws, tgt) != 1 || w.scopeCount(t, ws, src) != 0 {
		t.Fatalf("the target customer must keep its scope: target %d source %d", w.scopeCount(t, ws, tgt), w.scopeCount(t, ws, src))
	}
}

// Second page with a lock wait: the page query waits on a row a writer deleted; the pages that follow and the confirming pass leave no source row.
func TestRewriteSecondPageWaitsOnALockedRowAndStillFinishes(t *testing.T) {
	w := newWorld(t, "lock-page")
	ws := w.a
	src, tgt := w.id(ws, "merged"), w.id(ws, "cust")
	for _, c := range w.moreCategories(t, ws, 6) {
		if err := w.insert(t, ws, "category", c, "customer", src); err != nil {
			t.Fatal(err)
		}
	}
	h := w.holder(t, ws, `DELETE FROM kb_audience_scopes WHERE id = (SELECT id FROM kb_audience_scopes WHERE scope_id = '`+src.String()+`' ORDER BY id OFFSET 2 LIMIT 1)`)
	done := w.rewriteAsync(ws, src, tgt, 2)
	waitForLockWait(t, w)
	if _, err := h.Exec(bg, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if w.scopeCount(t, ws, src) != 0 || w.scopeCount(t, ws, tgt) != 5 {
		t.Fatalf("source %d target %d", w.scopeCount(t, ws, src), w.scopeCount(t, ws, tgt))
	}
}

// Two deliveries of the same merge at once: both succeed, every row moved exactly once.
func TestTwoRewritesOfTheSameSourceAreIdempotent(t *testing.T) {
	w := newWorld(t, "lock-twice")
	ws := w.a
	src, tgt := w.id(ws, "merged"), w.id(ws, "cust")
	for _, c := range w.moreCategories(t, ws, 4) {
		if err := w.insert(t, ws, "category", c, "customer", src); err != nil {
			t.Fatal(err)
		}
	}
	h := w.holder(t, ws, `UPDATE kb_audience_scopes SET scope_id = scope_id WHERE scope_id = '`+src.String()+`'`)
	d1, d2 := w.rewriteAsync(ws, src, tgt, 2), w.rewriteAsync(ws, src, tgt, 3)
	waitForLockWait(t, w)
	if _, err := h.Exec(bg, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if e1, e2 := <-d1, <-d2; e1 != nil || e2 != nil {
		t.Fatalf("%v / %v", e1, e2)
	}
	if w.scopeCount(t, ws, src) != 0 || w.scopeCount(t, ws, tgt) != 4 {
		t.Fatalf("source %d target %d", w.scopeCount(t, ws, src), w.scopeCount(t, ws, tgt))
	}
}

// A page of one row whose row a writer deleted comes back empty while more rows remain: the confirming check starts another pass.
func TestRewriteEmptyPageWithRowsLeftIsNotTheEnd(t *testing.T) {
	w := newWorld(t, "lock-empty")
	ws := w.a
	src, tgt := w.id(ws, "merged"), w.id(ws, "cust")
	for _, c := range w.moreCategories(t, ws, 3) {
		if err := w.insert(t, ws, "category", c, "customer", src); err != nil {
			t.Fatal(err)
		}
	}
	h := w.holder(t, ws, `DELETE FROM kb_audience_scopes WHERE id = (SELECT id FROM kb_audience_scopes WHERE scope_id = '`+src.String()+`' ORDER BY id LIMIT 1)`)
	done := w.rewriteAsync(ws, src, tgt, 1)
	waitForLockWait(t, w)
	if _, err := h.Exec(bg, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if w.scopeCount(t, ws, src) != 0 || w.scopeCount(t, ws, tgt) != 2 {
		t.Fatalf("source %d target %d", w.scopeCount(t, ws, src), w.scopeCount(t, ws, tgt))
	}
}

// A merge undo in flight (the source row updated, not committed): the rewrite waits, then sees "not merged" and moves nothing.
func TestRewriteWaitsForAnUndoInFlightAndThenMovesNothing(t *testing.T) {
	w := newWorld(t, "lock-undo")
	ws := w.a
	src, tgt := w.id(ws, "merged"), w.id(ws, "cust")
	if err := w.insert(t, ws, "category", w.id(ws, "cat"), "customer", src); err != nil {
		t.Fatal(err)
	}
	h := w.holder(t, ws, `UPDATE customers SET merged_into_customer_id = NULL WHERE id = '`+src.String()+`'`)
	done := w.rewriteAsync(ws, src, tgt, 0)
	waitForLockWait(t, w)
	if _, err := h.Exec(bg, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if w.scopeCount(t, ws, src) != 1 || w.scopeCount(t, ws, tgt) != 0 {
		t.Fatalf("source %d target %d", w.scopeCount(t, ws, src), w.scopeCount(t, ws, tgt))
	}
}
