//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F12-U31 (R-F12-13): the heartbeat columns do not fire touch_updated_at, so updated_at does not move (and the service allocates no sync id for them); holder, epoch, idle and mode_handover changes
// and content writes do. content_version is NOT enforced by the database: 13.1 and R-F12-13 put the bump in the writers (lock-mode PUT, restore, compaction, F12-U15 and later), so this
// test only checks the column shape and that one content-write statement works; the "bumped only by content writes" rule belongs to the F12-U15 handler tests.
func TestF12U31LockColumnsAndTouch(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	ws := wsA.String()
	doc := `md5('` + ws + `' || 'doc')::uuid`
	exec := func(q string) {
		t.Helper()
		if _, err := su.Exec(ctx, strings.ReplaceAll(q, ":DOC:", doc)); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	moves := func(set string) bool {
		t.Helper()
		exec(`UPDATE documents SET updated_at = '2000-01-01' WHERE id = :DOC:`)
		exec(`UPDATE documents SET ` + set + ` WHERE id = :DOC:`)
		return len(column(t, e, `SELECT 'x' FROM documents WHERE id = `+doc+` AND updated_at > '2000-01-02'`)) == 1
	}
	for _, set := range []string{"edit_lock_until = now(), edit_lock_last_beat_at = now()", "edit_lock_conn = 'c1', edit_lock_since = now()", "last_seq = last_seq + 1, collab_state = 'active', last_edited_at = now()"} {
		if moves(set) {
			t.Errorf("updated_at moved for: %s", set)
		}
	}
	for _, set := range []string{"edit_lock_holder = md5('" + ws + "' || 'u3')::uuid, edit_lock_until = now() + interval '1 minute'", "edit_lock_epoch = edit_lock_epoch + 1", "edit_lock_idle_since = now()", "mode_handover = 'to_yjs'", "content_json = '{\"a\":1}', content_version = content_version + 1", "content_json = '{\"a\":2}', content_version = content_version + 1"} {
		if !moves(set) {
			t.Errorf("updated_at did not move for: %s", set)
		}
	}
	if got := column(t, e, `SELECT content_version::text FROM documents WHERE id = `+doc); got[0] != "2" {
		t.Errorf("content_version %s after two single-statement content writes, want 2", got[0])
	}
	exec(`UPDATE documents SET title = 'T', edit_lock_epoch = 7, edit_lock_until = now() WHERE id = :DOC:`)
	if got := column(t, e, `SELECT content_version::text FROM documents WHERE id = `+doc); got[0] != "2" {
		t.Errorf("content_version %s after metadata and lock updates, want 2", got[0])
	}
	if got := column(t, e, `SELECT is_nullable || coalesce(column_default, '') FROM information_schema.columns WHERE table_name = 'documents' AND column_name = 'content_version'`); got[0] != "NO0" {
		t.Errorf("content_version column: %s, want NOT NULL DEFAULT 0", got[0])
	}
}
