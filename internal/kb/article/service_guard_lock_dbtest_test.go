//go:build dbtest

package article_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/article"
)

// guardHeld reports whether some transaction holds the workspace guard lock (the probe takes and drops the session form of the same key).
func (l *lockRig) guardHeld(t *testing.T) bool {
	t.Helper()
	var got bool
	key := "kbguard:" + l.ws.String()
	if err := l.probe.QueryRow(bg, `SELECT pg_try_advisory_lock(hashtextextended($1, 0))`, key).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got {
		if _, err := l.probe.Exec(bg, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, key); err != nil {
			t.Fatal(err)
		}
	}
	return !got
}

func retry40001(t *testing.T, err error) {
	t.Helper()
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "40001" {
		t.Fatalf("want 40001, got %v", err)
	}
}

// begun runs sql in a fresh transaction of its own connection and leaves it open.
func (l *lockRig) begun(t *testing.T, sql string, args ...any) *pgx.Conn {
	t.Helper()
	cn := l.conn(t)
	if err := l.try(cn, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if err := l.try(cn, sql, args...); err != nil {
		t.Fatal(err)
	}
	return cn
}

// Both orders of a publish against the narrowing of its category: the second writer fails at once with 40001 (no wait, no deadlock); after the
// first commits, the retry of the whole transaction sees the committed state and is refused (23514).
func TestGuardPublishThenNarrowingFailsFastThenRefusedOnRetry(t *testing.T) {
	l, f := newGuardFixture(t, "lock-pub-first")
	a := l.draft(t, kb.AudienceCustomers, f.cust)
	pub := l.begun(t, pubSQL(a.ID))
	if !l.guardHeld(t) {
		t.Fatal("a guarded publish must hold the workspace guard lock")
	}
	narrow := l.conn(t)
	retry40001(t, l.try(narrow, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.cust.ID))
	if err := l.try(pub, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(narrow, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.cust.ID), categoryGuard)
}

func TestGuardNarrowingThenPublishFailsFastThenRefusedOnRetry(t *testing.T) {
	l, f := newGuardFixture(t, "lock-narrow-first")
	a := l.draft(t, kb.AudienceCustomers, f.cust)
	narrow := l.begun(t, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.cust.ID)
	pub := l.conn(t)
	retry40001(t, l.try(pub, pubSQL(a.ID)))
	if err := l.try(narrow, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(pub, pubSQL(a.ID)), articleGuard)
}

func TestGuardReparentAndNarrowingOfTheNewAncestorExcludeEachOther(t *testing.T) {
	l, f := newGuardFixture(t, "lock-reparent")
	child := l.r.cat(t, l.ws, "Child", kb.AudiencePublic, nil)
	l.published(t, kb.AudiencePublic, child)
	narrow := l.begun(t, `UPDATE kb_categories SET audience = 'customers' WHERE id = $1`, f.pub.ID)
	move := l.conn(t)
	retry40001(t, l.try(move, `UPDATE kb_categories SET parent_id = $1 WHERE id = $2`, f.pub.ID, child.ID))
	if err := l.try(narrow, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(move, `UPDATE kb_categories SET parent_id = $1 WHERE id = $2`, f.pub.ID, child.ID), categoryGuard)
}

func TestGuardArchiveAndPublishExcludeEachOther(t *testing.T) {
	l, f := newGuardFixture(t, "lock-archive")
	a := l.draft(t, kb.AudiencePublic, f.pub)
	arch := l.begun(t, `UPDATE kb_categories SET archived_at = now() WHERE id = $1`, f.pub.ID)
	retry40001(t, l.try(l.conn(t), pubSQL(a.ID)))
	if err := l.try(arch, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(l.conn(t), pubSQL(a.ID)), articleGuard)
}

func TestGuardArticleMovedBetweenChainsIsCheckedAgainstTheNewChain(t *testing.T) {
	l, f := newGuardFixture(t, "lock-move")
	a := l.published(t, kb.AudiencePublic, f.pub)
	narrow := l.begun(t, `UPDATE kb_categories SET audience = 'internal' WHERE id = $1`, f.cust.ID)
	retry40001(t, l.try(l.conn(t), `UPDATE kb_articles SET category_id = $1 WHERE id = $2`, f.cust.ID, a.ID))
	if err := l.try(narrow, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(l.conn(t), `UPDATE kb_articles SET category_id = $1 WHERE id = $2`, f.cust.ID, a.ID), articleGuard)
}

func TestGuardTriggerFailsPromptlyWhileAnotherTransactionHoldsTheLock(t *testing.T) {
	l, f := newGuardFixture(t, "lock-held")
	a := l.draft(t, kb.AudienceCustomers, f.cust)
	holder := l.begun(t, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "kbguard:"+l.ws.String())
	raw := l.conn(t)
	retry40001(t, l.try(raw, pubSQL(a.ID)))
	if err := l.try(holder, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if err := l.try(raw, pubSQL(a.ID)); err != nil {
		t.Fatalf("the whole-transaction retry must pass once the lock is free: %v", err)
	}
}

func TestGuardUnrelatedEditsTakeNoWorkspaceLock(t *testing.T) {
	l, f := newGuardFixture(t, "lock-unrelated")
	a := l.published(t, kb.AudienceCustomers, f.cust)
	edit := l.begun(t, `UPDATE kb_articles SET title = 'x', category_id = category_id, audience = audience, status = status WHERE id = $1`, a.ID)
	if l.guardHeld(t) {
		t.Fatal("an edit that changes no guarded value took the workspace lock")
	}
	if err := l.try(edit, `UPDATE kb_articles SET audience = 'internal' WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if !l.guardHeld(t) {
		t.Fatal("an audience change must take the workspace lock")
	}
	if err := l.try(edit, `COMMIT`); err != nil {
		t.Fatal(err)
	}
}

// A service update that supplies the audience and the category it already has changes no guarded value: it must not wait behind a guarded writer.
func TestGuardUnchangedAudienceAndCategoryUpdatesTakeNoWorkspaceLock(t *testing.T) {
	l, f := newGuardFixture(t, "lock-unchanged")
	a := l.published(t, kb.AudienceCustomers, f.cust)
	holder := l.begun(t, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "kbguard:"+l.ws.String())
	done := make(chan error, 1)
	go func() {
		_, err := l.r.svc.Update(l.r.ctx, internal(l.ws), article.UpdateInput{ID: a.ID, ExpectedVersion: 1, Title: ptr("same"), Audience: ptr(kb.AudienceCustomers), Category: article.Some(&f.cust.ID)})
		done <- err
	}()
	if err := finished(t, done, "the unchanged update"); err != nil {
		t.Fatalf("an update that changes no guarded value waited for or failed on the guard: %v", err)
	}
	if err := l.try(holder, `COMMIT`); err != nil {
		t.Fatal(err)
	}
}
