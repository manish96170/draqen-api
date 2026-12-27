//go:build dbtest

package scopes_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/kb/scopes"
)

// A writer of the target row that has not committed: the move waits on the unique index and, after the commit, fails with ErrMergeRetry; the
// retry (a new transaction) drops the source row.
func TestRewriteRetriesAfterAConcurrentInsertOfTheTargetRow(t *testing.T) {
	w := newWorld(t, "merge-race")
	ws := w.a
	src, tgt, cat := w.id(ws, "merged"), w.id(ws, "cust"), w.id(ws, "cat")
	if err := w.insert(t, ws, "category", cat, "customer", src); err != nil {
		t.Fatal(err)
	}
	cn := w.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.Exec(bg, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.Exec(bg, `INSERT INTO kb_audience_scopes (id, workspace_id, target_type, target_id, scope_type, scope_id) VALUES (gen_random_uuid(), $1, 'category', $2, 'customer', $3)`, ws, cat, tgt); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := w.rewrite(t, ws, 0); done <- err }()
	waitForLockWait(t, w)
	if _, err := cn.Exec(bg, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, scopes.ErrMergeRetry) {
		t.Fatalf("want ErrMergeRetry, got %v", err)
	}
	if res, err := w.rewrite(t, ws, 0); err != nil || res.Dropped != 1 || w.count(t, ws, cat) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func waitForLockWait(t *testing.T, w *world) {
	t.Helper()
	cn := w.tdb.OwnerConn(t)
	for i := 0; i < 2000; i++ {
		var n int
		if err := cn.QueryRow(bg, `SELECT count(*) FROM pg_locks l WHERE NOT l.granted AND l.locktype IN ('transactionid', 'tuple') AND l.pid <> pg_backend_pid()
  AND EXISTS (SELECT 1 FROM pg_locks r WHERE r.pid = l.pid AND r.database = (SELECT oid FROM pg_database WHERE datname = current_database()))`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		cn.Exec(bg, `SELECT pg_sleep(0.01)`) //nolint:errcheck
	}
	t.Fatal("no backend waits for a lock")
}
