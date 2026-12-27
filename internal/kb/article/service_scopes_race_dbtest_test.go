//go:build dbtest

package article_test

import (
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
)

// both runs two writers of one article held at a barrier on its row lock, then releases them together: one waits on the row, the other behind
// it on the language lock. It returns their errors.
func (l *lockRig) both(t *testing.T, id uuid.UUID, a, b func() error) (error, error) {
	t.Helper()
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM kb_articles WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, l.ws, id)
	var wg sync.WaitGroup
	var ea, eb error
	wg.Add(2)
	go func() { defer wg.Done(); ea = a() }()
	go func() { defer wg.Done(); eb = b() }()
	l.waitOn(t, "kb_articles", id)
	l.waitForWaiters(t, 2)
	l.exec(t, `COMMIT`)
	wg.Wait()
	return ea, eb
}

func TestTwoScopeWritersWithTheSameVersionExactlyOneWins(t *testing.T) {
	l := newLockRig(t, "sc-race")
	r, ws := l.r, l.ws
	a := r.scoped(t, ws, "A")
	put := func(c scopes.Ref) func() error {
		return func() error { _, err := r.setScopes(ws, a, c); return err }
	}
	ea, eb := l.both(t, a.ID, put(cust(ws, "1")), put(cust(ws, "2")))
	if (ea == nil) == (eb == nil) {
		t.Fatalf("exactly one wins: %v / %v", ea, eb)
	}
	if bad := firstNonNil(ea, eb); code(bad) != "conflict" {
		t.Fatalf("the loser gets the 409: %v", bad)
	}
	if r.rows(t, ws, a.ID) != 1 || r.count(t, ws, `SELECT version FROM kb_articles WHERE id = $1`, a.ID) != a.Version+1 {
		t.Fatal("one list, one bump")
	}
}

func firstNonNil(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// Scopes against an audience change: whichever runs first, the end state holds RULE-3 (rows only kept, never added, on another audience).
func TestScopesAgainstAnAudienceChangeEndInAValidState(t *testing.T) {
	l := newLockRig(t, "sc-aud-race")
	r, ws := l.r, l.ws
	a := r.scoped(t, ws, "A")
	ea, eb := l.both(t, a.ID,
		func() error { _, err := r.setScopes(ws, a, cust(ws, "1")); return err },
		func() error {
			_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: a.ID, ExpectedVersion: a.Version, Audience: ptr(kb.AudienceInternal)})
			return err
		})
	if (ea == nil) == (eb == nil) || code(firstNonNil(ea, eb)) != "conflict" {
		t.Fatalf("one wins, one is 409 (same version): %v / %v", ea, eb)
	}
	aud := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND audience = 'internal'`, a.ID)
	if rows := r.rows(t, ws, a.ID); rows > 1 || (ea != nil && rows != 0) || (eb != nil && (rows != 1 || aud != 0)) {
		t.Fatalf("rows %d audience-internal %d (%v / %v)", rows, aud, ea, eb)
	}
}

func TestScopesAgainstADeleteAndAMoveAndAPublish(t *testing.T) {
	l := newLockRig(t, "sc-more")
	r, ws := l.r, l.ws
	cat := r.cat(t, ws, "Cust", kb.AudienceCustomers, nil)
	other := r.cat(t, ws, "Other", kb.AudienceCustomers, nil)
	mk := func(title string) article.Article { return r.ready(t, ws, title, kb.AudienceCustomers, &cat) }
	del, mv, pb := mk("Del"), mk("Mv"), mk("Pb")
	ea, eb := l.both(t, del.ID, func() error { _, err := r.setScopes(ws, del, cust(ws, "1")); return err },
		func() error {
			return r.svc.Delete(r.ctx, internal(ws), article.DeleteInput{ID: del.ID, ExpectedVersion: del.Version})
		})
	if (ea == nil) == (eb == nil) || code(firstNonNil(ea, eb)) != "conflict" && code(firstNonNil(ea, eb)) != "not_found" {
		t.Fatalf("delete: %v / %v", ea, eb)
	}
	deleted := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND deleted_at IS NOT NULL`, del.ID)
	if (eb == nil) != (deleted == 1) || (ea == nil) != (r.rows(t, ws, del.ID) == 1) {
		t.Fatalf("delete end state: deleted %d rows %d (%v / %v)", deleted, r.rows(t, ws, del.ID), ea, eb)
	}
	ea, eb = l.both(t, mv.ID, func() error { _, err := r.setScopes(ws, mv, cust(ws, "1")); return err },
		func() error {
			_, err := r.svc.Update(r.ctx, internal(ws), article.UpdateInput{ID: mv.ID, ExpectedVersion: mv.Version, Category: article.Some(&other.ID)})
			return err
		})
	inOther := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND category_id = $2`, mv.ID, other.ID)
	if (ea == nil) == (eb == nil) || (eb == nil) != (inOther == 1) || (ea == nil) != (r.rows(t, ws, mv.ID) == 1) {
		t.Fatalf("move end state: other %d rows %d (%v / %v)", inOther, r.rows(t, ws, mv.ID), ea, eb)
	}
	ea, eb = l.both(t, pb.ID, func() error { _, err := r.setScopes(ws, pb, cust(ws, "1")); return err },
		func() error {
			_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: pb.ID, ExpectedVersion: pb.Version})
			return err
		})
	published := r.count(t, ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND status = 'published'`, pb.ID)
	if (ea == nil) == (eb == nil) || (eb == nil) != (published == 1) || (ea == nil) != (r.rows(t, ws, pb.ID) == 1) {
		t.Fatalf("publish end state: published %d rows %d (%v / %v)", published, r.rows(t, ws, pb.ID), ea, eb)
	}
}
