//go:build dbtest

package article_test

import "testing"

const insertChild = `INSERT INTO kb_categories (id, workspace_id, parent_id, slug, language, name, sort_key, path, depth)
  SELECT gen_random_uuid(), workspace_id, id, 'x', 'en', 'X', 'z', 'pub/x', 2 FROM kb_categories WHERE id = $1`

// The language rule is serialised by the workspace guard lock: a childless parent changing language and a child insert of the old language never both
// commit. The second writer fails with 40001 at once; its retry sees the committed state and is refused (23514).
func TestGuardLanguageChangeThenChildInsertFailsFastThenRefusedOnRetry(t *testing.T) {
	l, f := newGuardFixture(t, "lang-change-first")
	change := l.begun(t, `UPDATE kb_categories SET language = 'de' WHERE id = $1`, f.pub.ID)
	child := l.conn(t)
	retry40001(t, l.try(child, insertChild, f.pub.ID))
	if err := l.try(change, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(child, insertChild, f.pub.ID), languageGuard)
}

func TestGuardChildInsertThenLanguageChangeFailsFastThenRefusedOnRetry(t *testing.T) {
	l, f := newGuardFixture(t, "lang-child-first")
	child := l.begun(t, insertChild, f.pub.ID)
	change := l.conn(t)
	retry40001(t, l.try(change, `UPDATE kb_categories SET language = 'de' WHERE id = $1`, f.pub.ID))
	if err := l.try(child, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	refused(t, l.try(change, `UPDATE kb_categories SET language = 'de' WHERE id = $1`, f.pub.ID), languageGuard)
}
