//go:build dbtest

package article_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
)

func TestGuardSeesChainsDeeperThanFour(t *testing.T) {
	l, f := newGuardFixture(t, "shape-deep")
	parent := f.pub.ID
	var leaf uuid.UUID
	for i := 0; i < 6; i++ {
		leaf = uuid.New()
		if err := l.try(l.owner, `INSERT INTO kb_categories (id, workspace_id, parent_id, slug, language, name, sort_key, path, depth, audience) VALUES ($1, $2, $3, $4, 'en', 'D', 'a', $5, 1, 'public')`,
			leaf, l.ws, parent, fmt.Sprintf("d%d", i), fmt.Sprintf("deep/%d", i)); err != nil {
			t.Fatal(err)
		}
		parent = leaf
	}
	leafCat := kb.Category{ID: leaf}
	l.published(t, kb.AudiencePublic, leafCat)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET audience = 'customers' WHERE id = $1`, f.pub.ID), categoryGuard)
}

func TestGuardCoversAnArticleWhoseLanguageDiffersFromItsCategory(t *testing.T) {
	l, f := newGuardFixture(t, "shape-lang")
	a := l.published(t, kb.AudiencePublic, f.pub)
	if err := l.try(l.owner, `UPDATE kb_articles SET language = 'de' WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(l.owner, `UPDATE kb_categories SET audience = 'customers' WHERE id = $1`, f.pub.ID), categoryGuard)
}

// A workspace move is refused: by the RLS WITH CHECK (42501) for every role under row-level security, and by the immutability trigger (23514) for a
// role that bypasses it.
func TestGuardRejectsAWorkspaceChange(t *testing.T) {
	l, f := newGuardFixture(t, "shape-ws")
	a := l.draft(t, kb.AudienceInternal, f.intl)
	for _, q := range []struct {
		sql string
		id  uuid.UUID
	}{{`UPDATE kb_categories SET workspace_id = gen_random_uuid() WHERE id = $1`, f.pub.ID}, {`UPDATE kb_articles SET workspace_id = gen_random_uuid() WHERE id = $1`, a.ID}} {
		err := l.try(l.owner, q.sql, q.id)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || (pg.Code != "42501" && (pg.Code != "23514" || pg.ConstraintName != "ck_kb_workspace_immutable")) {
			t.Fatalf("a workspace move must be refused, got %v", err)
		}
	}
}

// The migration repairs nothing: a published article that is already too wide keeps working until it or its category is written again.
func TestGuardLeavesExistingViolationsAloneUntilTheyAreWritten(t *testing.T) {
	l, f := newGuardFixture(t, "shape-existing")
	a := l.draft(t, kb.AudiencePublic, f.cust)
	if err := l.try(l.owner, `ALTER TABLE kb_articles DISABLE TRIGGER guard_published_audience_upd`); err != nil {
		t.Fatal(err)
	}
	if err := l.try(l.owner, pubSQL(a.ID)); err != nil {
		t.Fatal(err)
	}
	if err := l.try(l.owner, `ALTER TABLE kb_articles ENABLE TRIGGER guard_published_audience_upd`); err != nil {
		t.Fatal(err)
	}
	if err := l.try(l.owner, `UPDATE kb_articles SET title = 'edited' WHERE id = $1`, a.ID); err != nil {
		t.Fatalf("an unrelated write of a violating row must pass: %v", err)
	}
	refused(t, l.try(l.owner, `UPDATE kb_articles SET category_id = $2 WHERE id = $1`, a.ID, f.intl.ID), articleGuard)
}

func TestGuardRaisesAtOnceUnderRepeatableRead(t *testing.T) {
	l, f := newGuardFixture(t, "shape-rr")
	a := l.draft(t, kb.AudienceCustomers, f.cust)
	for _, iso := range []string{"REPEATABLE READ", "SERIALIZABLE"} {
		cn := l.conn(t)
		if err := l.try(cn, `BEGIN ISOLATION LEVEL `+iso+`; SELECT count(*) FROM kb_categories`); err != nil {
			t.Fatal(err)
		}
		retry40001(t, l.try(cn, pubSQL(a.ID)))
		retry40001(t, l.try(l.conn(t), `BEGIN ISOLATION LEVEL `+iso+`; UPDATE kb_categories SET audience = 'internal' WHERE id = '`+f.cust.ID.String()+`'`))
	}
}

func TestGuardIgnoresTemporaryTablesThatShadowTheRealOnes(t *testing.T) {
	l, f := newGuardFixture(t, "shape-temp")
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

func (l *lockRig) appTx(t *testing.T, ws string) pgx.Tx {
	t.Helper()
	cn, err := pgx.Connect(bg, l.r.tdb.DSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cn.Close(bg) })
	tx, err := cn.Begin(bg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(bg) })
	if _, err = tx.Exec(bg, `SELECT set_config('app.workspace_id', $1, true)`, ws); err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestGuardRunsAsTheAppRoleUnderRLSAndFailsClosedOnInvisibleRows(t *testing.T) {
	l, f := newGuardFixture(t, "shape-app")
	other := uid("shape-app/other")
	l.r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+other.String()+"', false);\nALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;\n"+
		"INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('"+other.String()+"', 'w-other-guard', 'W', '{}');\nALTER TABLE workspaces FORCE ROW LEVEL SECURITY;")
	l.published(t, kb.AudiencePublic, f.pub)
	_, err := l.appTx(t, l.ws.String()).Exec(bg, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.pub.ID)
	refused(t, err, categoryGuard)
	var eff string
	if err := l.appTx(t, other.String()).QueryRow(bg, `SELECT kb_chain_audience($1, $2)`, l.ws, f.pub.ID).Scan(&eff); err != nil || eff != "internal" {
		t.Fatalf("a chain invisible under RLS must count as internal: %q %v", eff, err)
	}
}

// A tenant role that moves a row to another workspace is refused by the RLS WITH CHECK (42501) before the immutability trigger is reached.
func TestGuardTenantMoveIsRefusedByRLSFirst(t *testing.T) {
	l, f := newGuardFixture(t, "shape-move")
	_, err := l.appTx(t, l.ws.String()).Exec(bg, `UPDATE kb_categories SET workspace_id = gen_random_uuid() WHERE id = $1`, f.pub.ID)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "42501" {
		t.Fatalf("want 42501 from the RLS WITH CHECK, got %v", err)
	}
}
