//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// val runs a query that returns one value as text.
func val(t testing.TB, tx pgx.Tx, sql string, args ...any) string {
	t.Helper()
	var s *string
	if err := tx.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if s == nil {
		return "<null>"
	}
	return *s
}

func must(t testing.TB, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// categoryStatus is the fixture status of each category (the guard copies the category from the status).
var categoryStatus = map[string]string{"backlog": "st1", "started": "st2", "completed": "st3", "canceled": "st4", "unstarted": "st5"}

// newIssue inserts an issue of the fixture team ENG (t1) as the context user and returns its id; typeTag is the fixture tag of the issue type.
func newIssue(t testing.TB, tx pgx.Tx, ws uuid.UUID, number int, typeTag, category string, extraCols, extraVals string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	sql := fmt.Sprintf(`INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key%s) VALUES ($1, $2, $3, $4, $5, 'T', $6, $7, 'm'%s)`, extraCols, extraVals)
	must(t, tx, sql, id, ws, iq(ws, "t1"), number, iq(ws, typeTag), iq(ws, categoryStatus[category]), category)
	return id
}

// F04-U50: issues_touch, issues_status_guard (the stamps follow the category), the counts triggers and the parent guard, as draqen_app under RLS.
func TestIssuesTouchStatusAndCounts(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	i := newIssue(t, tx, wsA, 20, "it1", "started", "", "")
	if got := val(t, tx, `SELECT (started_at IS NOT NULL)::text || (completed_at IS NULL)::text || version FROM issues WHERE id = $1`, i); got != "truetrue1" {
		t.Errorf("a started issue: %s", got)
	}
	must(t, tx, `UPDATE issues SET status_category = 'completed' WHERE id = $1`, i)
	if got := val(t, tx, `SELECT (completed_at IS NOT NULL)::text || (canceled_at IS NULL)::text || version FROM issues WHERE id = $1`, i); got != "truetrue1" {
		t.Errorf("completed: stamp and version (a category change is a counter-only update): %s", got)
	}
	must(t, tx, `UPDATE issues SET status_category = 'canceled' WHERE id = $1`, i)
	if got := val(t, tx, `SELECT (completed_at IS NULL)::text || (canceled_at IS NOT NULL)::text FROM issues WHERE id = $1`, i); got != "truetrue" {
		t.Errorf("canceled clears completed_at: %s", got)
	}
	must(t, tx, `UPDATE issues SET status_category = 'started' WHERE id = $1`, i)
	if got := val(t, tx, `SELECT (completed_at IS NULL)::text || (canceled_at IS NULL)::text FROM issues WHERE id = $1`, i); got != "truetrue" {
		t.Errorf("reopen clears the stamps: %s", got)
	}
}

func TestIssuesTouchAndCounts(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	i := newIssue(t, tx, wsA, 20, "it1", "started", "", "")
	// touch: user-facing column bumps version and updated_at; sort_key and rich text do not bump version; rich text bumps content_version
	must(t, tx, `UPDATE issues SET title = 'New', sort_key = 'zz' WHERE id = $1`, i)
	if got := val(t, tx, `SELECT version::text || '/' || content_version FROM issues WHERE id = $1`, i); got != "2/0" {
		t.Errorf("version after a title edit and a reorder: %s, want 2/0", got)
	}
	must(t, tx, `UPDATE issues SET description_json = '{"schema":1}', description_text = 'hello world' WHERE id = $1`, i)
	if got := val(t, tx, `SELECT version::text || '/' || content_version FROM issues WHERE id = $1`, i); got != "2/1" {
		t.Errorf("version after a rich-text save: %s, want 2/1", got)
	}
	must(t, tx, `UPDATE issues SET title = title WHERE id = $1`, i)
	if got := val(t, tx, `SELECT version::text FROM issues WHERE id = $1`, i); got != "2" {
		t.Errorf("a no-op update bumped the version: %s", got)
	}
	if got := val(t, tx, `SELECT (search @@ to_tsquery('simple', 'hello'))::text || title_text || priority_sort FROM issues WHERE id = $1`, i); got != "truenew5" {
		t.Errorf("generated columns: %s", got)
	}
}

func TestIssuesCountsFollowTheRows(t *testing.T) {
	e := setup(t)
	e.issuesFixtureRows(t)
	tx, done := issTx(e, t, wsA, iq(wsA, "u1"), "internal")
	defer done()
	i := newIssue(t, tx, wsA, 20, "it1", "started", "", "")
	// counts: the fixture team has backlog 4, started 1 (+ this one), unstarted 1
	cnt := func(cat string) string {
		return val(t, tx, `SELECT coalesce((SELECT n FROM team_issue_counts WHERE team_id = $1 AND status_category = $2), 0)::text`, iq(wsA, "t1"), cat)
	}
	if got := cnt("started"); got != "2" {
		t.Errorf("started count %s, want 2", got)
	}
	must(t, tx, `UPDATE issues SET status_category = 'backlog' WHERE id = $1`, i)
	if cnt("started") != "1" || cnt("backlog") != "5" {
		t.Errorf("category change: %s %s", cnt("started"), cnt("backlog"))
	}
	must(t, tx, `UPDATE issues SET archived_at = now() WHERE id = $1`, i)
	if cnt("backlog") != "4" {
		t.Errorf("archive leaves the count: %s", cnt("backlog"))
	}
	must(t, tx, `UPDATE issues SET archived_at = NULL WHERE id = $1`, i)
	must(t, tx, `UPDATE issues SET deleted_at = now() WHERE id = $1`, i)
	if cnt("backlog") != "4" {
		t.Errorf("trash leaves the count: %s", cnt("backlog"))
	}
	must(t, tx, `UPDATE issues SET deleted_at = NULL WHERE id = $1`, i)
	must(t, tx, `DELETE FROM issues WHERE id = $1`, i)
	if cnt("backlog") != "4" || cnt("started") != "1" {
		t.Errorf("delete of a counted issue: backlog %s started %s, want 4 and 1", cnt("backlog"), cnt("started"))
	}
	must(t, tx, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key)
	  SELECT gen_random_uuid(), $1, $2, 100 + g, $3, 'B', $4, 'unstarted', 'q' FROM generate_series(1, 5) g`, wsA, iq(wsA, "t1"), iq(wsA, "it1"), iq(wsA, "st5"))
	if cnt("unstarted") != "6" {
		t.Errorf("bulk insert: unstarted %s, want 6", cnt("unstarted"))
	}
	must(t, tx, `DELETE FROM issues WHERE team_id = $1 AND number BETWEEN 101 AND 105`, iq(wsA, "t1"))
	if cnt("unstarted") != "1" {
		t.Errorf("bulk delete: unstarted %s, want 1", cnt("unstarted"))
	}
	// the status number and a negative drift cannot be written by hand
	if _, st := try(tx, `UPDATE team_issue_counts SET n = -1 WHERE team_id = $1`, iq(wsA, "t1")); st != "23514" {
		t.Errorf("negative count: %q", st)
	}
	if _, st := try(tx, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key) VALUES (gen_random_uuid(), $1, $2, 91, $3, 'dup', $4, 'backlog', 'x')`,
		wsA, iq(wsA, "t1"), iq(wsA, "it1"), iq(wsA, "st1")); st != "23505" {
		t.Errorf("unique (team_id, number): %q", st)
	}
}
