//go:build dbtest

package category_test

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
)

// both runs two writers of one category held at a barrier on its row lock, then releases them together, so they queue behind the holder and
// run in either order. It returns their errors.
func (l *lockRig) both(t *testing.T, id uuid.UUID, a, b func() error) (error, error) {
	t.Helper()
	l.exec(t, l.owner, `BEGIN`)
	l.exec(t, l.owner, `SELECT 1 FROM kb_categories WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, l.ws, id)
	var wg sync.WaitGroup
	var ea, eb error
	wg.Add(2)
	go func() { defer wg.Done(); ea = a() }()
	go func() { defer wg.Done(); eb = b() }()
	l.waitOnRow(t, id)
	l.waitWaiters(t, 2)
	l.exec(t, l.owner, `COMMIT`)
	wg.Wait()
	return ea, eb
}

// waitWaiters blocks until n backends other than the test's own wait for a lock of this database (bounded poll).
func (l *lockRig) waitWaiters(t *testing.T, n int) {
	t.Helper()
	var db uint32
	if err := l.probe.QueryRow(bg, `SELECT oid FROM pg_database WHERE datname = current_database()`).Scan(&db); err != nil {
		t.Fatal(err)
	}
	var own, probe int
	if err := l.owner.QueryRow(bg, `SELECT pg_backend_pid()`).Scan(&own); err != nil {
		t.Fatal(err)
	}
	if err := l.probe.QueryRow(bg, `SELECT pg_backend_pid()`).Scan(&probe); err != nil {
		t.Fatal(err)
	}
	mine := []int{own, probe}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var got int
		if err := l.probe.QueryRow(bg, `SELECT count(DISTINCT w.pid) FROM pg_locks w
WHERE w.locktype IN ('transactionid', 'advisory', 'tuple') AND NOT w.granted AND w.pid <> ALL($2)
  AND EXISTS (SELECT 1 FROM pg_locks r WHERE r.pid = w.pid AND r.locktype = 'relation' AND r.database = $1)`, db, mine).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got >= n {
			return
		}
	}
	t.Fatalf("fewer than %d backends wait", n)
}

func (r *rig) put(ws uuid.UUID, id uuid.UUID, version int, refs ...scopes.Ref) func() error {
	return func() error {
		_, err := r.svc.SetScopes(r.ctx, actor(ws), category.ScopesInput{ID: id, ExpectedVersion: version, Scopes: refs})
		return err
	}
}

func TestTwoSetScopesWithTheSameVersionExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "sc-race-ver")
	r, ws := l.r, l.ws
	r.seedScopes(t, ws)
	c := r.scopedCat(t, ws, "Cat A", nil)
	ea, eb := l.both(t, c.ID, r.put(ws, c.ID, c.Version, cust(ws, "1")), r.put(ws, c.ID, c.Version, cust(ws, "2")))
	if (ea == nil) == (eb == nil) {
		t.Fatalf("exactly one wins: %v / %v", ea, eb)
	}
	if bad := ea; bad == nil || code(bad) != "conflict" {
		if bad = eb; code(bad) != "conflict" {
			t.Fatalf("the loser gets the 409: %v / %v", ea, eb)
		}
	}
	if r.rows(t, ws, c.ID) != 1 || r.version(t, ws, c.ID) != c.Version+1 {
		t.Fatal("one list, one bump")
	}
}

func TestTwoSetScopesWithoutAVersionBothApplyInSomeOrder(t *testing.T) {
	l := newLockRig(t, "sc-race-last")
	r, ws := l.r, l.ws
	r.seedScopes(t, ws)
	c := r.scopedCat(t, ws, "Cat A", nil)
	ea, eb := l.both(t, c.ID, r.put(ws, c.ID, 0, cust(ws, "1")), r.put(ws, c.ID, 0, cust(ws, "2")))
	if ea != nil || eb != nil {
		t.Fatalf("no unique violation and no error: %v / %v", ea, eb)
	}
	if r.rows(t, ws, c.ID) != 1 || r.version(t, ws, c.ID) != c.Version+2 {
		t.Fatalf("last write wins: rows %d version %d", r.rows(t, ws, c.ID), r.version(t, ws, c.ID))
	}
}

// Against an audience change to internal: whichever runs first the end state holds RULE-3. The scope write first stores its row and the
// audience change then answers 409 (the scope bump moved the version); the audience change first makes the non-empty list a 422.
func TestSetScopesAgainstAnAudienceChangeEndsInAValidState(t *testing.T) {
	l := newLockRig(t, "sc-race-aud")
	r, ws := l.r, l.ws
	r.seedScopes(t, ws)
	c := r.scopedCat(t, ws, "Cat A", nil)
	ea, eb := l.both(t, c.ID, r.put(ws, c.ID, 0, cust(ws, "1")), func() error {
		_, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: c.Version, Audience: ptr(kb.AudienceInternal)})
		return err
	})
	internal := r.count(t, ws, `SELECT count(*) FROM kb_categories WHERE id = $1 AND audience = 'internal'`, c.ID)
	switch rows := r.rows(t, ws, c.ID); {
	case ea == nil && eb != nil && code(eb) == "conflict" && rows == 1 && internal == 0:
	case eb == nil && code(ea) == kb.CodeScopesNeedCustomers && rows == 0 && internal == 1:
	default:
		t.Fatalf("rows %d internal %d (%v / %v)", rows, internal, ea, eb)
	}
}

func TestSetScopesAgainstAMoveAndADelete(t *testing.T) {
	l := newLockRig(t, "sc-race-mv")
	r, ws := l.r, l.ws
	r.seedScopes(t, ws)
	home := r.scopedCat(t, ws, "Cat Home", nil)
	mv := r.scopedCat(t, ws, "Cat Mover", nil)
	ea, eb := l.both(t, mv.ID, r.put(ws, mv.ID, 0, cust(ws, "1")), func() error {
		_, err := r.svc.Move(r.ctx, actor(ws), category.MoveInput{ID: mv.ID, Parent: category.Some(&home.ID)})
		return err
	})
	if ea != nil || eb != nil || r.rows(t, ws, mv.ID) != 1 {
		t.Fatalf("a move and a scope change both apply: %v / %v rows %d", ea, eb, r.rows(t, ws, mv.ID))
	}
	if p, d := r.get(t, ws, mv.ID); p != "cat-home/cat-mover" || d != 2 {
		t.Fatalf("moved to %q %d", p, d)
	}
	del := r.scopedCat(t, ws, "Cat Gone", nil)
	ea, eb = l.both(t, del.ID, r.put(ws, del.ID, 0, cust(ws, "1")), func() error {
		return r.svc.Delete(r.ctx, actor(ws), category.DeleteInput{ID: del.ID})
	})
	deleted := r.count(t, ws, `SELECT count(*) FROM kb_categories WHERE id = $1 AND deleted_at IS NOT NULL`, del.ID)
	if eb != nil || deleted != 1 || (ea == nil) != (r.rows(t, ws, del.ID) == 1) || (ea != nil && code(ea) != "not_found") {
		t.Fatalf("delete wins either way, the scope change before it keeps its row: %v / %v rows %d", ea, eb, r.rows(t, ws, del.ID))
	}
}
