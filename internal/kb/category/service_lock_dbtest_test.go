//go:build dbtest

package category_test

import (
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

// The documented lock order for the article publish and audience-change transactions (KB-06/07): FOR SHARE on the category chain rows
// first, then the article row. The narrowing check locks the category FOR UPDATE and then counts published articles, so it waits for such a
// transaction and sees its article after the commit.
func TestNarrowingSerialisesWithAPublishThatHoldsTheCategoryShareLock(t *testing.T) {
	ws := wsID("race-publish")
	r := newRig(t, ws)
	c := r.create(t, ws, "Pub", nil)
	pub := r.tdb.OwnerConn(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pub.Exec(bg, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`SELECT set_config('app.workspace_id', $1, false)`, ws.String())
	mustExec(`BEGIN`)
	mustExec(`SELECT 1 FROM kb_categories WHERE workspace_id = $1 AND id = $2 FOR SHARE`, ws, c.ID)

	done := make(chan error, 1)
	in := kb.AudienceInternal
	go func() {
		_, err := r.svc.Update(r.ctx, actor(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: &in})
		done <- err
	}()
	probe := r.tdb.OwnerConn(t)
	deadline := time.Now().Add(20 * time.Second)
	for waiting := false; !waiting; {
		if time.Now().After(deadline) {
			t.Fatal("the narrowing never waited for the category lock")
		}
		if err := probe.QueryRow(bg, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND locktype IN ('transactionid', 'tuple'))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case err := <-done:
		t.Fatalf("the narrowing did not wait for the share lock: %v", err)
	default:
	}
	mustExec(articleSQL(ws, c.ID, "late", "public", "published"))
	mustExec(`COMMIT`)
	select {
	case err := <-done:
		if code(err) != category.CodeAudienceNarrower {
			t.Fatalf("the narrowing must see the article published before the lock was released: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the narrowing did not finish after the commit")
	}
}
