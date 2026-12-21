//go:build dbtest

package article_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// The database backstop of RULE-4 (migration published_audience_guard): the tests write with the schema owner, past the services.

const (
	articleGuard  = "ck_kb_articles_published_audience"
	categoryGuard = "ck_kb_categories_published_audience"
	languageGuard = "ck_kb_categories_parent_language"
)

func pubSQL(id uuid.UUID) string {
	return `SET CONSTRAINTS ALL DEFERRED;
UPDATE kb_article_versions v SET state = 'published' FROM kb_articles a WHERE a.id = '` + id.String() + `' AND v.id = a.draft_version_id;
UPDATE kb_articles SET status = 'published', published_version_id = draft_version_id, draft_version_id = NULL, published_at = now() WHERE id = '` + id.String() + `'`
}

func (l *lockRig) conn(t *testing.T) *pgx.Conn {
	t.Helper()
	cn := l.r.tdb.OwnerConn(t)
	if _, err := cn.Exec(bg, `SELECT set_config('app.workspace_id', $1, false)`, l.ws.String()); err != nil {
		t.Fatal(err)
	}
	return cn
}

func (l *lockRig) try(cn *pgx.Conn, sql string, args ...any) error {
	_, err := cn.Exec(bg, sql, args...)
	return err
}

// refused fails the test unless err is the check violation of the named guard.
func refused(t *testing.T, err error, guard string) {
	t.Helper()
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23514" || pg.ConstraintName != guard {
		t.Fatalf("want 23514 %s, got %v", guard, err)
	}
}

// guardFixture is a public, a customers and an internal root category.
type guardFixture struct{ pub, cust, intl kb.Category }

func newGuardFixture(t *testing.T, tag string) (*lockRig, guardFixture) {
	l := newLockRig(t, tag)
	r, ws := l.r, l.ws
	return l, guardFixture{r.cat(t, ws, "Pub", kb.AudiencePublic, nil), r.cat(t, ws, "Cust", kb.AudienceCustomers, nil), r.cat(t, ws, "Int", kb.AudienceInternal, nil)}
}

func (l *lockRig) draft(t *testing.T, aud kb.Audience, c kb.Category) article.Article {
	t.Helper()
	return l.r.create(t, l.ws, article.CreateInput{Title: "A", Audience: aud, CategoryID: &c.ID})
}

func (l *lockRig) published(t *testing.T, aud kb.Audience, c kb.Category) article.Article {
	t.Helper()
	a := l.draft(t, aud, c)
	if err := l.try(l.owner, pubSQL(a.ID)); err != nil {
		t.Fatal(err)
	}
	return a
}
