//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
)

// A publisher that locked the article row first (no service lock protocol) races a narrowing. Both orders are held at a barrier: the second
// writer is seen waiting in pg_locks on the category row, then the first commits. Nothing sleeps; a deadlock would fail with 40P01.

func TestGuardPublishWaitsForANarrowingAndIsRefusedAfterIt(t *testing.T) {
	l, f := newGuardFixture(t, "guard-race-narrow-first")
	a := l.draft(t, kb.AudienceCustomers, f.cust)
	narrow, pub := l.conn(t), l.conn(t)
	if err := l.try(narrow, `BEGIN; UPDATE kb_categories SET audience = 'internal' WHERE id = '`+f.cust.ID.String()+`'`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- l.try(pub, pubSQL(a.ID)) }()
	l.waitOn(t, "kb_categories", f.cust.ID)
	notYet(t, done, "the publish")
	if err := l.try(narrow, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, finished(t, done, "the publish"), articleGuard)
	if n := l.r.ownerInt(t, l.ws, `SELECT count(*) FROM kb_articles WHERE id = $1 AND status = 'published'`, a.ID); n != 0 {
		t.Fatalf("the refused publish left the article published")
	}
}

func TestGuardNarrowingWaitsForAPublishAndIsRefusedAfterIt(t *testing.T) {
	l, f := newGuardFixture(t, "guard-race-publish-first")
	a := l.draft(t, kb.AudienceCustomers, f.cust)
	pub, narrow := l.conn(t), l.conn(t)
	if err := l.try(pub, `BEGIN;`+pubSQL(a.ID)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- l.try(narrow, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.cust.ID)
	}()
	l.waitOn(t, "kb_categories", f.cust.ID)
	notYet(t, done, "the narrowing")
	if err := l.try(pub, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, finished(t, done, "the narrowing"), categoryGuard)
	if n := l.r.ownerInt(t, l.ws, `SELECT count(*) FROM kb_categories WHERE id = $1 AND audience = 'customers'`, f.cust.ID); n != 1 {
		t.Fatalf("the refused narrowing changed the category")
	}
}
