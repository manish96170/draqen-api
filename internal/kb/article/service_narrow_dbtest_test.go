//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

// The article side holds FOR SHARE on its chain while it writes: a category narrowing started meanwhile waits for the article transaction and
// then counts the article published before the lock was released (the narrowing check of KB-05 sees it). The test plays the article side by
// hand: share lock of the chain, then the publish, then commit.
func TestNarrowingWaitsForAnArticleTransactionThatHoldsTheChainShareLock(t *testing.T) {
	l := newLockRig(t, "lock-narrow")
	r, ws := l.r, l.ws
	c := r.cat(t, ws, "Pub", kb.AudiencePublic, nil)
	a := r.create(t, ws, article.CreateInput{Title: "Late", Audience: kb.AudiencePublic, CategoryID: &c.ID})
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT id FROM kb_categories WHERE workspace_id = $1 AND id = $2 ORDER BY depth, id FOR SHARE`, ws, c.ID)
	done := make(chan error, 1)
	go func() {
		_, err := r.cats.Update(r.ctx, internal(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: ptr(kb.AudienceInternal)})
		done <- err
	}()
	l.waitOn(t, "kb_categories", c.ID)
	notYet(t, done, "the narrowing")
	l.exec(t, `SET CONSTRAINTS ALL DEFERRED`)
	l.exec(t, `UPDATE kb_article_versions v SET state = 'published' FROM kb_articles x WHERE x.id = $1 AND v.id = x.draft_version_id`, a.ID)
	l.exec(t, `UPDATE kb_articles SET status = 'published', published_version_id = draft_version_id, draft_version_id = NULL WHERE id = $1`, a.ID)
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "the narrowing"); code(err) != category.CodeAudienceNarrower {
		t.Fatalf("the narrowing must see the article published before the lock was released: %v", err)
	}
}
