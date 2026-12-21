//go:build dbtest

package article_test

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

// A conforming publisher holds the workspace guard lock (kb.LockGuard) and the chain share lock while it publishes: a category narrowing started
// meanwhile waits for the guard lock, then counts the article published before the lock was released (the narrowing check of KB-05 sees it).
func TestNarrowingWaitsForAnArticleTransactionThatHoldsTheWorkspaceGuardLock(t *testing.T) {
	l := newLockRig(t, "lock-narrow")
	r, ws := l.r, l.ws
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Late", Audience: kb.AudiencePublic, CategoryID: &c.ID})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "kbguard:"+ws.String())
	l.exec(t, `SELECT id FROM kb_categories WHERE workspace_id = $1 AND id = $2 ORDER BY depth, id FOR SHARE`, ws, c.ID)
	done := make(chan error, 1)
	go func() {
		_, err := r.cats.Update(r.ctx, internal(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: ptr(kb.AudienceInternal)})
		done <- err
	}()
	l.waitAdvisory(t)
	notYet(t, done, "the narrowing")
	l.exec(t, `SET CONSTRAINTS ALL DEFERRED`)
	l.exec(t, `UPDATE kb_article_versions v SET state = 'published' FROM kb_articles x WHERE x.id = $1 AND v.id = x.draft_version_id`, a.ID)
	l.exec(t, `UPDATE kb_articles SET status = 'published', published_version_id = draft_version_id, draft_version_id = NULL WHERE id = $1`, a.ID)
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "the narrowing"); code(err) != category.CodeAudienceNarrower {
		t.Fatalf("the narrowing must see the article published before the lock was released: %v", err)
	}
}

// waitAdvisory blocks until a backend that is none of the test's own connections waits for an advisory lock of this test's database (bounded poll).
func (l *lockRig) waitAdvisory(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(bg, 20*time.Second)
	defer cancel()
	for {
		var n int
		if err := l.probe.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND database = $1 AND pid <> ALL($2)`, l.db, l.mine).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		if ctx.Err() != nil {
			t.Fatal("no backend waits for an advisory lock")
		}
	}
}
