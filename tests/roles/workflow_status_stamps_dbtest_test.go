//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// stamps is one letter per stamp column in the order started, completed, canceled: y when set.
func stamps(t testing.TB, tx pgx.Tx, id uuid.UUID) string {
	t.Helper()
	return val(t, tx, `SELECT status_category || ' ' || CASE WHEN started_at IS NULL THEN 'n' ELSE 'y' END || CASE WHEN completed_at IS NULL THEN 'n' ELSE 'y' END
		|| CASE WHEN canceled_at IS NULL THEN 'n' ELSE 'y' END FROM issues WHERE id = $1`, id)
}

// F06-01 (RULE-13 of F04): the category is copied from the status, started_at is set once on the first started entry, completed_at and canceled_at are set on entry and cleared on reopen.
func TestStatusGuardCategoryAndStamps(t *testing.T) {
	e, _ := guardEnv(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	if err := guardInsert(t, tx, 430, gq("t1"), gq("it1"), gq("st1"), "completed", true); err != nil { // the writer says completed, the status st1 is backlog
		t.Fatal(err)
	}
	var i uuid.UUID
	if err := tx.QueryRow(context.Background(), `SELECT id FROM issues WHERE workspace_id = $1 AND number = 430`, wsA).Scan(&i); err != nil {
		t.Fatal(err)
	}
	if got := stamps(t, tx, i); got != "backlog nnn" {
		t.Errorf("the category of the status wins on insert: %s", got)
	}
	steps := []struct{ name, status, want string }{
		{"entering a started status", "st2", "started ynn"},
		{"entering completed keeps started_at", "st3", "completed yyn"},
		{"entering canceled clears completed_at", "st4", "canceled yny"},
		{"reopening into started clears canceled_at", "st2", "started ynn"},
		{"a later unstarted status keeps the first started_at", "st5", "unstarted ynn"},
	}
	for _, s := range steps {
		must(t, tx, `UPDATE issues SET status_id = $2 WHERE id = $1`, i, iq(wsA, s.status))
		if got := stamps(t, tx, i); got != s.want {
			t.Errorf("%s: %s, want %s", s.name, got, s.want)
		}
	}
	first := val(t, tx, `SELECT started_at::text FROM issues WHERE id = $1`, i)
	must(t, tx, `UPDATE issues SET status_id = $2 WHERE id = $1`, i, iq(wsA, "st2"))
	if again := val(t, tx, `SELECT started_at::text FROM issues WHERE id = $1`, i); again != first {
		t.Errorf("started_at moved on the second started entry: %s then %s", first, again)
	}
	must(t, tx, `UPDATE issues SET status_id = $2 WHERE id = $1`, i, iq(wsA, "st3"))
	done1 := val(t, tx, `SELECT completed_at::text FROM issues WHERE id = $1`, i)
	must(t, tx, `UPDATE issues SET status_id = $2 WHERE id = $1`, i, iq(wsA, "st3"))
	if again := val(t, tx, `SELECT completed_at::text FROM issues WHERE id = $1`, i); again != done1 {
		t.Errorf("completed_at moved without a change of status: %s then %s", done1, again)
	}
}

// F06-01: an insert straight into a completed status stamps completed_at and not started_at; a category-only update (the recompute job) is not re-checked.
func TestStatusGuardInsertAndCategoryOnly(t *testing.T) {
	e, _ := guardEnv(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	if err := guardInsert(t, tx, 440, gq("t1"), gq("it1"), gq("st3"), "backlog", true); err != nil {
		t.Fatal(err)
	}
	if got := val(t, tx, `SELECT status_category || ' ' || (started_at IS NULL)::text || (completed_at IS NOT NULL)::text FROM issues WHERE number = 440 AND workspace_id = $1`, wsA); got != "completed truetrue" {
		t.Errorf("insert into a completed status: %s", got)
	}
	must(t, tx, `UPDATE issues SET status_category = 'started' WHERE number = 440 AND workspace_id = $1`, wsA)
	if got := val(t, tx, `SELECT status_category || ' ' || (started_at IS NOT NULL)::text || (completed_at IS NULL)::text FROM issues WHERE number = 440 AND workspace_id = $1`, wsA); got != "started truetrue" {
		t.Errorf("a category-only update keeps the stub stamps: %s", got)
	}
}
