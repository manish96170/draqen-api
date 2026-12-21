//go:build dbtest

package article_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// Lock order of the hand-off of KB-05: an article transaction share-locks its category chain root to leaf BEFORE the article row; the
// category writers lock their set FOR UPDATE root to leaf in one statement. The tests observe the waits in pg_locks by the ctid of the exact
// row; nothing sleeps.

type lockRig struct {
	r     *rig
	ws    uuid.UUID
	owner *pgx.Conn
	probe *pgx.Conn
	// mine are the backend pids of the test's own connections (the lock holder and the probe); db is the oid of this test's database.
	mine []int
	db   uint32
}

func newLockRig(t *testing.T, tag string) *lockRig {
	ws := uid(tag)
	r := newRig(t, ws)
	l := &lockRig{r: r, ws: ws, owner: r.tdb.OwnerConn(t), probe: r.tdb.OwnerConn(t)}
	for _, c := range []*pgx.Conn{l.owner, l.probe} {
		if _, err := c.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
			t.Fatal(err)
		}
		var pid int
		if err := c.QueryRow(bg, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		l.mine = append(l.mine, pid)
	}
	if err := l.probe.QueryRow(bg, `SELECT oid FROM pg_database WHERE datname = current_database()`).Scan(&l.db); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *lockRig) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := l.owner.Exec(bg, sql, args...); err != nil {
		t.Fatalf("%.60s: %v", sql, err)
	}
}

// waitOn blocks until a backend waits for the row lock of the exact row (table, id): it holds that row's heavyweight tuple lock and waits for a
// transaction id. The probe polls pg_locks until the deadline, filtered by the relation, page and tuple of this test's row.
func (l *lockRig) waitOn(t *testing.T, table string, id uuid.UUID) {
	t.Helper()
	var ctid string
	if err := l.probe.QueryRow(bg, fmt.Sprintf(`SELECT ctid::text FROM %s WHERE workspace_id = $1 AND id = $2`, table), l.ws, id).Scan(&ctid); err != nil {
		t.Fatal(err)
	}
	var page, tup int
	if _, err := fmt.Sscanf(ctid, "(%d,%d)", &page, &tup); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	for {
		var waiting bool
		// this test's database and row only; the waiter is none of the test's own connections
		if err := l.probe.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM pg_locks t JOIN pg_locks w ON w.pid = t.pid
WHERE t.locktype = 'tuple' AND t.granted AND t.database = $3 AND t.relation = '%s'::regclass AND t.page = $1 AND t.tuple = $2
  AND w.locktype = 'transactionid' AND NOT w.granted AND NOT (t.pid = ANY($4)))`, table), page, tup, l.db, l.mine).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("no backend waits for the row lock of %s %s", table, id)
		}
	}
}

func finished(t *testing.T, done chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatalf("%s did not finish", what)
		return nil
	}
}

func notYet(t *testing.T, done chan error, what string) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("%s did not wait for the lock: %v", what, err)
	default:
	}
}

// An article create under a leaf category waits while a category writer holds FOR UPDATE on an ANCESTOR, and completes after the commit: the
// chain is locked root to leaf in one statement, not only the leaf.
func TestCreateWaitsForTheAncestorCategoryLock(t *testing.T) {
	l := newLockRig(t, "lock-create")
	r, ws := l.r, l.ws
	top := r.cat(t, ws, "Top", kb.AudiencePublic, nil)
	mid := r.cat(t, ws, "Mid", kb.AudiencePublic, &top.ID)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM kb_categories WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, ws, top.ID)
	done := make(chan error, 1)
	go func() {
		_, err := r.svc.Create(r.ctx, internal(ws), article.CreateInput{Title: "Leafy", CategoryID: &mid.ID})
		done <- err
	}()
	l.waitOn(t, "kb_categories", top.ID)
	notYet(t, done, "the create")
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "the create"); err != nil {
		t.Fatal(err)
	}
}

// An update that moves an article into another category takes the share lock of the target chain first: it waits while a category writer
// holds the target ancestor, and the category writer that already holds the article's share lock never deadlocks with it.
func TestUpdateIntoACategoryWaitsForTheTargetChain(t *testing.T) {
	l := newLockRig(t, "lock-update")
	r, ws := l.r, l.ws
	from := r.cat(t, ws, "From", kb.AudiencePublic, nil)
	top := r.cat(t, ws, "Top", kb.AudiencePublic, nil)
	to := r.cat(t, ws, "To", kb.AudiencePublic, &top.ID)
	a := r.create(t, ws, article.CreateInput{Title: "Mover", CategoryID: &from.ID})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM kb_categories WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, ws, top.ID)
	done := make(chan error, 1)
	go func() {
		_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Category: article.Some(&to.ID)})
		done <- err
	}()
	l.waitOn(t, "kb_categories", top.ID)
	notYet(t, done, "the move")
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "the move"); err != nil {
		t.Fatal(err)
	}
}
