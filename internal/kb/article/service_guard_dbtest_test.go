//go:build dbtest

package article_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/kb"
)

func TestGuardRefusesPublishingWiderThanTheCategory(t *testing.T) {
	l, f := newGuardFixture(t, "guard-publish")
	for _, c := range []struct {
		aud kb.Audience
		cat kb.Category
	}{{kb.AudiencePublic, f.cust}, {kb.AudienceCustomers, f.intl}, {kb.AudiencePublic, f.intl}} {
		a := l.draft(t, c.aud, c.cat)
		refused(t, l.try(l.owner, pubSQL(a.ID)), articleGuard)
	}
	l.published(t, kb.AudienceInternal, f.intl)
	l.published(t, kb.AudienceCustomers, f.cust)
	l.published(t, kb.AudienceInternal, f.cust)
	l.published(t, kb.AudiencePublic, f.pub)
}

func TestGuardRefusesNarrowingACategoryBelowItsPublishedArticles(t *testing.T) {
	l, f := newGuardFixture(t, "guard-narrow")
	l.published(t, kb.AudiencePublic, f.pub)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET audience = 'customers' WHERE id = $1`, f.pub.ID), categoryGuard)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.pub.ID), categoryGuard)
	l.published(t, kb.AudienceInternal, f.cust)
	if err := l.try(l.owner, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.cust.ID); err != nil {
		t.Fatalf("an internal article does not exceed any category: %v", err)
	}
}

func TestGuardRefusesNarrowingAnAncestorOfAPublishedArticle(t *testing.T) {
	l, f := newGuardFixture(t, "guard-ancestor")
	child := l.r.cat(t, l.ws, "Child", kb.AudiencePublic, &f.pub.ID)
	l.published(t, kb.AudienceCustomers, child)
	if err := l.try(l.owner, `UPDATE kb_categories SET audience = 'customers' WHERE id = $1`, f.pub.ID); err != nil {
		t.Fatalf("a customers article fits a customers chain: %v", err)
	}
	refused(t, l.try(l.owner, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.pub.ID), categoryGuard)
}

func TestGuardRefusesReparentingIntoANarrowerChain(t *testing.T) {
	l, f := newGuardFixture(t, "guard-reparent")
	child := l.r.cat(t, l.ws, "Child", kb.AudiencePublic, nil)
	l.published(t, kb.AudiencePublic, child)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET parent_id = $1 WHERE id = $2`, f.cust.ID, child.ID), categoryGuard)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET parent_id = $1 WHERE id = $2`, f.intl.ID, child.ID), categoryGuard)
	if err := l.try(l.owner, `UPDATE kb_categories SET parent_id = $1 WHERE id = $2`, f.pub.ID, child.ID); err != nil {
		t.Fatalf("reparenting under a public category: %v", err)
	}
}

func TestGuardRefusesWideningAPublishedArticleAndMovingItToANarrowerCategory(t *testing.T) {
	l, f := newGuardFixture(t, "guard-article-update")
	a := l.published(t, kb.AudienceCustomers, f.cust)
	refused(t, l.try(l.owner, `UPDATE kb_articles SET audience = 'public' WHERE id = $1`, a.ID), articleGuard)
	b := l.published(t, kb.AudiencePublic, f.pub)
	refused(t, l.try(l.owner, `UPDATE kb_articles SET category_id = $1 WHERE id = $2`, f.cust.ID, b.ID), articleGuard)
	refused(t, l.try(l.owner, `UPDATE kb_articles SET category_id = NULL, audience = 'customers' WHERE id = $1`, a.ID), articleGuard)
	if err := l.try(l.owner, `UPDATE kb_articles SET audience = 'internal' WHERE id = $1`, a.ID); err != nil {
		t.Fatalf("narrowing the article: %v", err)
	}
}

func TestGuardRefusesRestoringAPublishedArticleIntoANarrowerChain(t *testing.T) {
	l, f := newGuardFixture(t, "guard-restore")
	a := l.published(t, kb.AudiencePublic, f.pub)
	if err := l.try(l.owner, `UPDATE kb_articles SET deleted_at = now() WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.try(l.owner, `UPDATE kb_categories SET audience = 'customers' WHERE id = $1`, f.pub.ID); err != nil {
		t.Fatalf("a deleted article does not hold a category: %v", err)
	}
	refused(t, l.try(l.owner, `UPDATE kb_articles SET deleted_at = NULL WHERE id = $1`, a.ID), articleGuard)
	if err := l.try(l.owner, `UPDATE kb_articles SET deleted_at = NULL, audience = 'customers' WHERE id = $1`, a.ID); err != nil {
		t.Fatalf("restore with a fitting audience: %v", err)
	}
}

func TestGuardLeavesDraftsArchivedAndDeletedArticlesUnconstrained(t *testing.T) {
	l, f := newGuardFixture(t, "guard-free")
	d := l.draft(t, kb.AudiencePublic, f.intl)
	if err := l.try(l.owner, `UPDATE kb_articles SET status = 'archived', audience = 'public' WHERE id = $1`, d.ID); err != nil {
		t.Fatalf("archived: %v", err)
	}
	p := l.published(t, kb.AudienceCustomers, f.cust)
	if err := l.try(l.owner, `UPDATE kb_articles SET deleted_at = now(), audience = 'public' WHERE id = $1`, p.ID); err != nil {
		t.Fatalf("deleted: %v", err)
	}
	if err := l.try(l.owner, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.cust.ID); err != nil {
		t.Fatalf("no live published article is wider: %v", err)
	}
}
