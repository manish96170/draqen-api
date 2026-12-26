//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
	"github.com/manish96170/draqen-api/internal/kb/category"
)

func TestPublishWaitsForTheGuardAndSeesTheNarrowedCategory(t *testing.T) {
	l := newLockRig(t, "race-narrow")
	r, ws := l.r, l.ws
	c := r.cat(t, ws, "Open", kb.AudienceCustomers, nil)
	a := r.ready(t, ws, "N", kb.AudienceCustomers, &c)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "kbguard:"+ws.String())
	l.exec(t, `UPDATE kb_categories SET audience = 'internal' WHERE workspace_id = $1 AND id = $2`, ws, c.ID)
	done := make(chan error, 1)
	go func() {
		_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
		done <- err
	}()
	l.waitAdvisory(t)
	notYet(t, done, "the publish")
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "the publish"); code(err) != "gate_failed" {
		t.Fatalf("got %v", err)
	}
}

func TestNarrowingAfterAPublishIsRefused(t *testing.T) {
	ws := uid("race-narrow2")
	r := newRig(t, ws)
	c := r.cat(t, ws, "Open", kb.AudienceCustomers, nil)
	r.pub(t, ws, r.ready(t, ws, "N", kb.AudienceCustomers, &c))
	_, err := r.cats.Update(r.ctx, internal(ws), category.UpdateInput{ID: c.ID, ExpectedVersion: 1, Audience: ptr(kb.AudienceInternal)})
	if code(err) != category.CodeAudienceNarrower {
		t.Fatalf("got %v", err)
	}
}

// The publish transaction holds the guard lock, the chain share lock and then the article row; the writers in the other order of the lock
// protocol (a category writer: guard, category rows FOR UPDATE) wait without a deadlock.
func TestPublishHoldsTheGuardLock(t *testing.T) {
	l := newLockRig(t, "race-guard")
	r, ws := l.r, l.ws
	a := r.ready(t, ws, "G", kb.AudienceInternal, nil)
	l.exec(t, `BEGIN`)
	l.exec(t, `SELECT 1 FROM kb_articles WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, ws, a.ID)
	done := make(chan error, 1)
	go func() {
		_, err := r.svc.Publish(r.ctx, internal(ws), article.PublishInput{ID: a.ID, ExpectedVersion: a.Version})
		done <- err
	}()
	l.waitOn(t, "kb_articles", a.ID)
	if !l.guardHeld(t) {
		t.Fatal("a publish now must hold the workspace guard lock while it waits for the row")
	}
	l.exec(t, `COMMIT`)
	if err := finished(t, done, "the publish"); err != nil {
		t.Fatal(err)
	}
}
