//go:build dbtest

package article_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
)

func serialisationFailure(t *testing.T, err error) {
	t.Helper()
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "40001" {
		t.Fatalf("want 40001, got %v", err)
	}
}

// A category writer under REPEATABLE READ waits for a publisher's share lock and would then count articles with its older snapshot: the guard
// refuses with 40001 instead of committing a published article that is too wide.
func TestGuardNarrowingUnderRepeatableReadAfterAPublishIsASerialisationFailure(t *testing.T) {
	l, f := newGuardFixture(t, "guard-rr-narrow")
	a := l.draft(t, kb.AudienceCustomers, f.cust)
	narrow, pub := l.conn(t), l.conn(t)
	if err := l.try(narrow, `BEGIN ISOLATION LEVEL REPEATABLE READ; SELECT count(*) FROM kb_categories`); err != nil {
		t.Fatal(err)
	}
	if err := l.try(pub, `BEGIN;`+pubSQL(a.ID)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- l.try(narrow, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.cust.ID)
	}()
	l.waitOn(t, "kb_categories", f.cust.ID)
	if err := l.try(pub, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	serialisationFailure(t, finished(t, done, "the narrowing"))
}

func TestGuardPublishUnderRepeatableReadIsASerialisationFailure(t *testing.T) {
	l, f := newGuardFixture(t, "guard-rr-publish")
	a := l.draft(t, kb.AudienceCustomers, f.cust)
	pub := l.conn(t)
	if err := l.try(pub, `BEGIN ISOLATION LEVEL REPEATABLE READ; SELECT count(*) FROM kb_categories`); err != nil {
		t.Fatal(err)
	}
	serialisationFailure(t, l.try(pub, pubSQL(a.ID)))
}

// Every chain is single-language (the services enforce it): the database refuses a parent of another language, so one advisory lock per language is enough.
func TestGuardRefusesAParentOfAnotherLanguage(t *testing.T) {
	l, f := newGuardFixture(t, "guard-xlang")
	child := l.r.cat(t, l.ws, "Child", kb.AudiencePublic, nil)
	root := l.r.cat(t, l.ws, "Under", kb.AudiencePublic, &f.pub.ID)
	if err := l.try(l.owner, `UPDATE kb_categories SET language = 'de' WHERE id = $1`, child.ID); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(l.owner, `UPDATE kb_categories SET parent_id = $1 WHERE id = $2`, f.pub.ID, child.ID), languageGuard)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET language = 'de' WHERE id = $1`, f.pub.ID), languageGuard)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET language = 'fr' WHERE id = $1`, root.ID), languageGuard)
	refused(t, l.try(l.owner, `INSERT INTO kb_categories (id, workspace_id, parent_id, slug, language, name, sort_key, path, depth) SELECT gen_random_uuid(), workspace_id, id, 'x', 'it', 'X', 'z', 'pub/x', 2 FROM kb_categories WHERE id = $1`, f.pub.ID), languageGuard)
}

func TestGuardIgnoresTemporaryTablesThatShadowTheRealOnes(t *testing.T) {
	l, f := newGuardFixture(t, "guard-temp")
	l.published(t, kb.AudiencePublic, f.pub)
	tx := l.appTx(t, l.ws.String())
	if _, err := tx.Exec(bg, `CREATE TEMP TABLE kb_articles (LIKE public.kb_articles)`); err != nil {
		t.Skipf("the app role has no TEMP privilege: %v", err)
	}
	if _, err := tx.Exec(bg, `CREATE TEMP TABLE kb_categories (LIKE public.kb_categories)`); err != nil {
		t.Fatal(err)
	}
	_, err := tx.Exec(bg, `UPDATE public.kb_categories SET audience = 'internal' WHERE id = $1`, f.pub.ID)
	refused(t, err, categoryGuard)
}
