//go:build dbtest

package category_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

// Lock order for article publish and audience-change transactions (hand-off for KB-06/07): FOR SHARE on the category chain rows root to
// leaf (ORDER BY depth, id) BEFORE the article row. The category writers lock their whole affected set root to leaf in one statement.

type lockRig struct {
	r     *rig
	ws    uuid.UUID
	owner *pgx.Conn
	probe *pgx.Conn
}

func newLockRig(t *testing.T, tag string) *lockRig {
	ws := wsID(tag)
	r := newRig(t, ws)
	l := &lockRig{r: r, ws: ws, owner: r.tdb.OwnerConn(t), probe: r.tdb.OwnerConn(t)}
	l.exec(t, l.owner, `SELECT set_config('app.workspace_id', $1, false)`, ws.String())
	l.exec(t, l.probe, `SELECT set_config('app.workspace_id', $1, false)`, ws.String())
	return l
}

func (l *lockRig) exec(t *testing.T, cn *pgx.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := cn.Exec(bg, sql, args...); err != nil {
		t.Fatalf("%.60s: %v", sql, err)
	}
}

func (l *lockRig) share(t *testing.T, ids ...uuid.UUID) {
	t.Helper()
	for _, id := range ids {
		l.exec(t, l.owner, `SELECT 1 FROM kb_categories WHERE workspace_id = $1 AND id = $2 FOR SHARE`, l.ws, id)
	}
}

// waitOnRow blocks until another backend waits for the row lock of the category: it holds the heavyweight tuple lock of that exact row
// (page, tuple of its ctid) and is itself waiting for a transaction id. No sleeps: the probe polls pg_locks until the deadline.
func (l *lockRig) waitOnRow(t *testing.T, id uuid.UUID) {
	t.Helper()
	var ctid string
	if err := l.probe.QueryRow(bg, `SELECT ctid::text FROM kb_categories WHERE workspace_id = $1 AND id = $2`, l.ws, id).Scan(&ctid); err != nil {
		t.Fatal(err)
	}
	var page, tup int
	if _, err := fmt.Sscanf(ctid, "(%d,%d)", &page, &tup); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		var waiting bool
		err := l.probe.QueryRow(bg, `SELECT EXISTS (SELECT 1 FROM pg_locks t JOIN pg_locks w ON w.pid = t.pid
WHERE t.locktype = 'tuple' AND t.granted AND t.relation = 'kb_categories'::regclass AND t.page = $1 AND t.tuple = $2
  AND w.locktype = 'transactionid' AND NOT w.granted)`, page, tup).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no backend waits for the row lock of category %s", id)
		}
	}
}

// A conforming publisher takes the workspace guard lock first (kb.LockGuard) and then the category share lock; the narrowing service waits for the
// guard lock, not for the row, and counts the article after the publisher committed (RULE-4).
func TestNarrowingSerialisesWithAPublishThatHoldsTheWorkspaceGuardLock(t *testing.T) {
	l := newLockRig(t, "race-publish")
	r, ws := l.r, l.ws
	c := r.create(t, ws, "Pub", nil)
	l.exec(t, l.owner, `BEGIN`)
	l.exec(t, l.owner, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "kbguard:"+ws.String())
	l.share(t, c.ID)
	done := make(chan error, 1)
	in := kb.AudienceInternal
	go func() {
		_, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: &in})
		done <- err
	}()
	l.waitAdvisory(t)
	select {
	case err := <-done:
		t.Fatalf("the narrowing did not wait for the guard lock: %v", err)
	default:
	}
	l.exec(t, l.owner, articleSQL(ws, c.ID, "late", "public", "published"))
	l.exec(t, l.owner, `COMMIT`)
	select {
	case err := <-done:
		if code(err) != category.CodeAudienceNarrower {
			t.Fatalf("the narrowing must see the article published before the lock was released: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the narrowing did not finish after the commit")
	}
}

// A move locks its whole set root to leaf in one statement: while a publisher holds the share lock of the target ancestor, the move waits
// on the ancestor WITHOUT holding the child, so the publisher can still lock the child and commit. With the child locked first this is a
// deadlock (publisher: ancestor then child; move: child then ancestor).
func TestMoveDoesNotDeadlockWithAPublisherLockingAncestorThenChild(t *testing.T) {
	l := newLockRig(t, "race-move")
	r, ws := l.r, l.ws
	p := r.create(t, ws, "Pp", nil)
	child := r.create(t, ws, "Child", &p.ID)
	target := r.create(t, ws, "Tt", nil)
	l.exec(t, l.owner, `BEGIN`)
	l.exec(t, l.owner, `SET LOCAL lock_timeout = '5s'`)
	l.share(t, target.ID)
	done := make(chan error, 1)
	go func() {
		_, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: child.ID, Parent: category.Some(&target.ID)})
		done <- err
	}()
	l.waitOnRow(t, target.ID)
	l.share(t, child.ID)
	l.exec(t, l.owner, `COMMIT`)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("move: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the move did not finish")
	}
	if p, d := r.get(t, ws, child.ID); p != "tt/child" || d != 2 {
		t.Fatalf("moved to %q %d", p, d)
	}
}

// waitAdvisory blocks until a backend that is none of the test's own connections waits for an advisory lock of this test's database (bounded poll).
func (l *lockRig) waitAdvisory(t *testing.T) {
	t.Helper()
	var db uint32
	if err := l.probe.QueryRow(bg, `SELECT oid FROM pg_database WHERE datname = current_database()`).Scan(&db); err != nil {
		t.Fatal(err)
	}
	var mine []int
	for _, c := range []*pgx.Conn{l.owner, l.probe} {
		var pid int
		if err := c.QueryRow(bg, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		mine = append(mine, pid)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := l.probe.QueryRow(bg, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND database = $1 AND pid <> ALL($2)`, db, mine).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	t.Fatal("no backend waits for an advisory lock")
}
