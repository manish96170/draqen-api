//go:build dbtest

package article_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/kb"
)

// waitAdvisory blocks until a backend that is none of the test's own connections waits for an advisory lock of this test's database.
func (l *lockRig) waitAdvisory(t *testing.T) {
	t.Helper()
	l.waitForWaiters(t, 1)
}

func TestGuardSerialisesTwoCategoryWritersThatJudgeEachOther(t *testing.T) {
	l, f := newGuardFixture(t, "guard-cat-race")
	child := l.r.cat(t, l.ws, "Child", kb.AudiencePublic, nil)
	l.published(t, kb.AudiencePublic, child)
	narrow, move := l.conn(t), l.conn(t)
	if err := l.try(narrow, `BEGIN; UPDATE kb_categories SET audience = 'customers' WHERE id = '`+f.pub.ID.String()+`'`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- l.try(move, `UPDATE kb_categories SET parent_id = $1 WHERE id = $2`, f.pub.ID, child.ID)
	}()
	l.waitAdvisory(t)
	notYet(t, done, "the reparent")
	if err := l.try(narrow, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, finished(t, done, "the reparent"), categoryGuard)
}

func TestGuardRefusesArchivingAndDeletingACategoryOfPublishedArticles(t *testing.T) {
	l, f := newGuardFixture(t, "guard-hide")
	l.published(t, kb.AudiencePublic, f.pub)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET archived_at = now() WHERE id = $1`, f.pub.ID), categoryGuard)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET deleted_at = now() WHERE id = $1`, f.pub.ID), categoryGuard)
	l.published(t, kb.AudienceInternal, f.cust)
	if err := l.try(l.owner, `UPDATE kb_categories SET archived_at = now() WHERE id = $1`, f.cust.ID); err != nil {
		t.Fatalf("an internal article fits an archived category: %v", err)
	}
	child := l.r.cat(t, l.ws, "Child", kb.AudiencePublic, &f.pub.ID)
	refused(t, l.try(l.owner, `UPDATE kb_categories SET archived_at = now() WHERE id = $1`, f.pub.ID), categoryGuard)
	l.published(t, kb.AudienceInternal, child)
}

func TestGuardPublishWaitsForAServiceWriterHoldingAnAncestorAndDoesNotDeadlock(t *testing.T) {
	l, f := newGuardFixture(t, "guard-ancestor-lock")
	leaf := l.r.cat(t, l.ws, "Leaf", kb.AudiencePublic, &f.pub.ID)
	a := l.draft(t, kb.AudiencePublic, leaf)
	writer, pub := l.conn(t), l.conn(t)
	if err := l.try(writer, `BEGIN; SELECT 1 FROM kb_categories WHERE id = '`+f.pub.ID.String()+`' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- l.try(pub, pubSQL(a.ID)) }()
	l.waitOn(t, "kb_categories", f.pub.ID)
	if err := l.try(writer, `SELECT 1 FROM kb_categories WHERE id = '`+leaf.ID.String()+`' FOR UPDATE`); err != nil {
		t.Fatalf("the writer must still reach the leaf: %v", err)
	}
	if err := l.try(writer, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := finished(t, done, "the publish"); err != nil {
		t.Fatal(err)
	}
}

func TestGuardUnrelatedPublishedArticleEditsDoNotLockTheChain(t *testing.T) {
	l, f := newGuardFixture(t, "guard-unrelated")
	a := l.published(t, kb.AudienceCustomers, f.cust)
	holder, edit := l.conn(t), l.conn(t)
	if err := l.try(holder, `BEGIN; SELECT 1 FROM kb_categories WHERE id = '`+f.cust.ID.String()+`' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	if err := l.try(edit, `SET lock_timeout = '3s'`); err != nil {
		t.Fatal(err)
	}
	if err := l.try(edit, `UPDATE kb_articles SET title = 'x', category_id = category_id, audience = audience, status = status WHERE id = $1`, a.ID); err != nil {
		t.Fatalf("an unrelated edit took the chain lock: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- l.try(l.conn(t), `UPDATE kb_articles SET audience = 'internal' WHERE id = $1`, a.ID) }()
	l.waitOn(t, "kb_categories", f.cust.ID)
	if err := l.try(holder, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := finished(t, done, "the audience change"); err != nil {
		t.Fatal(err)
	}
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

func TestGuardRunsAsTheAppRoleUnderRLS(t *testing.T) {
	l, f := newGuardFixture(t, "guard-app")
	other := uid("guard-app/other")
	l.r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+other.String()+"', false);\nALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;\n"+
		"INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('"+other.String()+"', 'w-other-guard', 'W', '{}');\nALTER TABLE workspaces FORCE ROW LEVEL SECURITY;")
	l.published(t, kb.AudiencePublic, f.pub)
	tx := l.appTx(t, l.ws.String())
	_, err := tx.Exec(bg, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.pub.ID)
	refused(t, err, categoryGuard)
	tx2 := l.appTx(t, other.String())
	var eff string
	if err := tx2.QueryRow(bg, `SELECT kb_chain_audience($1, $2)`, other, f.pub.ID).Scan(&eff); err != nil || eff != "internal" {
		t.Fatalf("the chain of another workspace must be invisible (internal, no rows): %q %v", eff, err)
	}
	if err := tx2.QueryRow(bg, `SELECT kb_chain_audience($1, $2)`, l.ws, f.pub.ID).Scan(&eff); err != nil || eff != "internal" {
		t.Fatalf("a foreign workspace id under RLS must see no chain: %q %v", eff, err)
	}
}
